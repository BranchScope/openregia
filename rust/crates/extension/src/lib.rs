//! Runs the small programs that others have written. Each is a module of WebAssembly with the usual interface of WASI, which Go, Rust and
//! TypeScript can all make: it reads lines and writes lines. It has no files, no network and no secrets: whatever it wants it asks for,
//! one line at a time, and whoever runs it decides. It can't go out of its memory, and it ends by force when it works too much.

mod wasi;

use serde_json::Value;
use std::collections::VecDeque;
use std::time::{Duration, Instant};
use wasmi::{CompilationMode, Config, Engine, Linker, Module, Store, StoreLimits, StoreLimitsBuilder, TrapCode};

/// Who runs a program, and answers it.
pub trait Host {
    /// What it asked for, and the answer that it reads.
    fn answer(&mut self, ask: Value) -> Value;
    /// Anything else that it wrote.
    fn said(&mut self, line: &str);
}

#[derive(Clone, Copy, Debug)]
pub struct Limits {
    /// Bytes.
    pub memory: usize,
    /// Instructions, more or less.
    pub work: u64,
    /// From beginning to end, answers included.
    pub time: Duration,
}

impl Default for Limits {
    fn default() -> Limits {
        Limits { memory: 64 << 20, work: 2_000_000_000, time: Duration::from_secs(60) }
    }
}

/// Why a program did not get to its end.
#[derive(Debug, PartialEq)]
pub enum Fault {
    /// It went on working too long.
    Work,
    Memory,
    Time,
    /// It said by itself that something went wrong.
    Left(i32),
    Broken(String),
}

/// A program, ready to run as many times as it is needed.
pub struct Program {
    engine: Engine,
    module: Module,
}

struct Running<H> {
    host: H,
    limits: StoreLimits,
    until: Instant,
    /// What it has not read yet.
    to_read: VecDeque<u8>,
    /// Lines that are not finished: of its answers and of its complaints.
    lines: [Vec<u8>; 2],
    fault: Option<Fault>,
}

/// The longest line, in bytes.
const LONGEST: usize = 4 << 20;
/// What a program asks for.
const ASKS: [&str; 3] = ["call", "fetch", "remember"];

impl<H: Host> Running<H> {
    fn wrote(&mut self, which: usize, b: &[u8]) -> Result<(), Fault> {
        let mut rest = b;
        while let Some(i) = rest.iter().position(|b| *b == b'\n') {
            self.lines[which].extend_from_slice(&rest[..i]);
            rest = &rest[i + 1..];
            let line = std::mem::take(&mut self.lines[which]);
            self.line(which, &line)?;
        }
        self.lines[which].extend_from_slice(rest);
        if self.lines[which].len() > LONGEST { Err(Fault::Memory) } else { Ok(()) }
    }

    fn line(&mut self, which: usize, line: &[u8]) -> Result<(), Fault> {
        let text = String::from_utf8_lossy(line);
        let text = text.trim();
        if text.is_empty() {
            return Ok(());
        }
        let ask = if which == 0 && text.starts_with('{') { serde_json::from_str::<Value>(text).ok() } else { None };
        match ask.filter(|a| ASKS.iter().any(|k| a.get(k).is_some())) {
            Some(a) => {
                self.in_time()?;
                let answer = self.host.answer(a);
                self.to_read.extend(answer.to_string().into_bytes());
                self.to_read.push_back(b'\n');
                self.in_time()
            }
            None => {
                self.host.said(text);
                Ok(())
            }
        }
    }

    fn in_time(&self) -> Result<(), Fault> {
        if Instant::now() > self.until { Err(Fault::Time) } else { Ok(()) }
    }
}

impl Program {
    /// Reads a module. The error says what is wrong with it.
    pub fn new(module: &[u8]) -> Result<Program, String> {
        let mut c = Config::default();
        c.consume_fuel(true).compilation_mode(CompilationMode::LazyTranslation); // most of a program in Go never runs
        let engine = Engine::new(&c);
        let module = Module::new(&engine, module).map_err(|e| e.to_string())?;
        if module.get_export("_start").is_none() || module.get_export("memory").is_none() {
            return Err("it is not a program for WASI".into());
        }
        if let Some(i) = module.imports().find(|i| i.module() != wasi::NAME) {
            return Err(format!("it wants {}.{}, which is not here", i.module(), i.name()));
        }
        Ok(Program { engine, module })
    }

    /// Runs it from the beginning to the end. The first line that it reads is `first`. The host comes back with what it has gathered.
    pub fn run<H: Host + 'static>(&self, first: &Value, host: H, l: Limits) -> (H, Result<(), Fault>) {
        let mut to_read: VecDeque<u8> = first.to_string().into_bytes().into();
        to_read.push_back(b'\n');
        let limits = StoreLimitsBuilder::new().memory_size(l.memory).memories(1).tables(8).instances(1).trap_on_grow_failure(true).build();
        let r = Running { host, limits, until: Instant::now() + l.time, to_read, lines: Default::default(), fault: None };
        let mut store = Store::new(&self.engine, r);
        store.limiter(|r| &mut r.limits);
        let done = self.go(&mut store, l.work);
        let mut r = store.into_data();
        // What it was writing when it ended.
        let done = match r.fault.take() {
            Some(f) => Err(f),
            None => done,
        };
        for i in 0..2 {
            let line = std::mem::take(&mut r.lines[i]);
            if !line.is_empty() && line.len() < LONGEST {
                let _ = r.line(1, &line);
            }
        }
        (r.host, done)
    }

    fn go<H: Host + 'static>(&self, store: &mut Store<Running<H>>, work: u64) -> Result<(), Fault> {
        let broken = |e: wasmi::Error| match (e.i32_exit_status(), e.as_trap_code()) {
            (Some(0), _) => None,
            (Some(n), _) => Some(Fault::Left(n)),
            (_, Some(TrapCode::OutOfFuel)) => Some(Fault::Work),
            (_, Some(TrapCode::GrowthOperationLimited)) => Some(Fault::Memory),
            _ => Some(Fault::Broken(e.to_string().lines().next().unwrap_or_default().into())),
        };
        store.set_fuel(work).map_err(|e| Fault::Broken(e.to_string()))?;
        let mut l = Linker::new(&self.engine);
        wasi::offer(&mut l, &self.module).map_err(|e| Fault::Broken(e.to_string()))?;
        let done = l.instantiate_and_start(&mut *store, &self.module).and_then(|i| i.get_typed_func::<(), ()>(&*store, "_start")?.call(&mut *store, ()));
        match done.err().and_then(broken) {
            Some(f) => Err(f),
            None => Ok(()),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[derive(Default)]
    struct Radio {
        asked: Vec<Value>,
        said: Vec<String>,
        slow: bool,
    }

    impl Host for Radio {
        fn answer(&mut self, ask: Value) -> Value {
            if self.slow {
                std::thread::sleep(Duration::from_millis(80));
            }
            self.asked.push(ask);
            serde_json::json!({"status": 200, "body": "here"})
        }
        fn said(&mut self, line: &str) {
            self.said.push(line.into());
        }
    }

    /// A program whose body is `what`. It can write the texts of the beginning of its memory, and read after them.
    fn program(texts: &str, what: &str) -> Program {
        let w = format!(
            r#"(module
            (import "wasi_snapshot_preview1" "fd_write" (func $write (param i32 i32 i32 i32) (result i32)))
            (import "wasi_snapshot_preview1" "fd_read" (func $read (param i32 i32 i32 i32) (result i32)))
            (import "wasi_snapshot_preview1" "proc_exit" (func $exit (param i32)))
            (import "wasi_snapshot_preview1" "path_open" (func $open (param i32 i32 i32 i32 i32 i64 i64 i32 i32) (result i32)))
            (memory (export "memory") 1)
            (data (i32.const 100) "{texts}")
            (func $say (param $from i32) (param $long i32)
                (i32.store (i32.const 0) (local.get $from)) (i32.store (i32.const 4) (local.get $long))
                (drop (call $write (i32.const 1) (i32.const 0) (i32.const 1) (i32.const 8))))
            (func $hear (result i32)
                (i32.store (i32.const 0) (i32.const 4096)) (i32.store (i32.const 4) (i32.const 4096))
                (drop (call $read (i32.const 0) (i32.const 0) (i32.const 1) (i32.const 8))) (i32.load (i32.const 8)))
            (func (export "_start") {what}))"#
        );
        Program::new(&wat::parse_str(w).unwrap()).unwrap()
    }

    fn run(p: &Program, l: Limits) -> (Radio, Result<(), Fault>) {
        p.run(&serde_json::json!({"event": "button"}), Radio::default(), l)
    }

    #[test]
    fn it_asks_and_reads_the_answer() {
        let ask = r#"{\"call\":\"GET\",\"path\":\"/api/stations\"}\n"#;
        let long = ask.replace("\\\"", "\"").replace("\\n", "\n").len();
        // It repeats what it hears: the event, then the answer.
        let p = program(
            ask,
            &format!(
                "(call $say (i32.const 4096) (call $hear)) (call $say (i32.const 100) (i32.const {long})) (call $say (i32.const 4096) (call $hear)) (call $say (i32.const 4096) (call $hear))"
            ),
        );
        for _ in 0..2 {
            let (r, done) = run(&p, Limits::default());
            assert_eq!((done, r.asked), (Ok(()), vec![serde_json::json!({"call": "GET", "path": "/api/stations"})]));
            assert_eq!(r.said, [r#"{"event":"button"}"#, r#"{"body":"here","status":200}"#], "and then there is nothing more to read");
        }
    }

    #[test]
    fn it_ends_when_it_goes_too_far() {
        let few = Limits { work: 5_000_000, ..Limits::default() };
        assert_eq!(run(&program("", "(loop $l (br $l))"), few).1, Err(Fault::Work));
        assert_eq!(run(&program("", "(loop $l (drop (memory.grow (i32.const 100))) (br $l))"), few).1, Err(Fault::Memory));
        assert_eq!(run(&program("", "(call $exit (i32.const 3))"), few).1, Err(Fault::Left(3)));
        assert_eq!(run(&program("bye", "(call $say (i32.const 100) (i32.const 3)) (call $exit (i32.const 0))"), few).0.said, ["bye"]);
        assert!(matches!(run(&program("", "(unreachable)"), few).1, Err(Fault::Broken(_))));
        assert!(matches!(run(&program("", "(i32.store (i32.const 70000) (i32.const 1))"), few).1, Err(Fault::Broken(_))), "nothing outside of its memory");
        let ask = r#"{\"fetch\":1}\n"#;
        let (r, done) = program(ask, "(loop $l (call $say (i32.const 100) (i32.const 12)) (br $l))").run(
            &Value::Null,
            Radio { slow: true, ..Default::default() },
            Limits { time: Duration::from_millis(200), ..few },
        );
        assert!(done == Err(Fault::Time) && r.asked.len() < 5, "{done:?}");
    }

    #[test]
    fn there_are_no_files() {
        // Every directory is refused, whatever the way.
        let open = "(if (i32.ne (call $open (i32.const 3) (i32.const 0) (i32.const 100) (i32.const 1) (i32.const 0) (i64.const -1) (i64.const -1) (i32.const 0) (i32.const 8)) (i32.const 52)) (then (unreachable)))";
        assert_eq!(run(&program("/", open), Limits::default()).1, Ok(()));
    }

    #[test]
    fn what_is_not_a_program_is_refused() {
        assert!(Program::new(b"hello").is_err() && Program::new(&wat::parse_str("(module)").unwrap()).is_err());
        let other = wat::parse_str(r#"(module (import "env" "shell" (func)) (memory (export "memory") 1) (func (export "_start")))"#).unwrap();
        assert!(Program::new(&other).err().unwrap().contains("env.shell"));
    }
}
