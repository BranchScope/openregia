//! The stock on its way to the carrier and back, as the carrier of OpenRegia 1.11 writes it: https://pkg.go.dev/encoding/gob. So whoever
//! comes from there, or goes back, loses none of their listeners.

use crate::stock::{File, Piece, Reel, Stock};
use base::Time;
use std::collections::{BTreeMap, HashMap};
use std::io::{self, Read, Write};

// ------------------------------------------------------------ writing

// The types that come with the language.
const INT: i64 = 2;
const BYTES: i64 = 5;
const STRING: i64 = 6;
// Ours, in the order in which they are described.
const STOCK: i64 = 65;
const REELS: i64 = 66;
const REEL: i64 = 67;
const PIECES: i64 = 68;
const PIECE: i64 = 69;
const OPENS: i64 = 70;
const INTS: i64 = 71;
const FILES: i64 = 72;
const FILE: i64 = 73;
const LIVES: i64 = 74;
const VOICE: i64 = 75;
const MOMENTS: i64 = 76;
const TIME: i64 = 77;
const STOCKS: i64 = 78;

#[derive(Default)]
struct Out(Vec<u8>);

impl Out {
    fn uint(&mut self, n: u64) {
        if n < 128 {
            return self.0.push(n as u8);
        }
        let b = n.to_be_bytes();
        let zeros = n.leading_zeros() as usize / 8;
        self.0.push((8 - zeros as u8).wrapping_neg());
        self.0.extend_from_slice(&b[zeros..]);
    }

    fn int(&mut self, n: i64) {
        self.uint(if n < 0 { (!n as u64) << 1 | 1 } else { (n as u64) << 1 });
    }

    fn bytes(&mut self, b: &[u8]) {
        self.uint(b.len() as u64);
        self.0.extend_from_slice(b);
    }

    /// The fields of a struct, each with its number. What is zero is left out.
    fn fields(&mut self, each: impl FnOnce(&mut Fields)) {
        let mut f = Fields { out: self, last: -1 };
        each(&mut f);
        self.uint(0);
    }

    fn list<T>(&mut self, l: &[T], mut each: impl FnMut(&mut Out, &T)) {
        self.uint(l.len() as u64);
        l.iter().for_each(|x| each(self, x));
    }

    fn map<K, V>(&mut self, m: &BTreeMap<K, V>, mut each: impl FnMut(&mut Out, &K, &V)) {
        self.uint(m.len() as u64);
        m.iter().for_each(|(k, v)| each(self, k, v));
    }

    /// Ends a message: how long it is comes first.
    fn message(&mut self, w: &mut impl Write) -> io::Result<()> {
        let mut n = Out::default();
        n.uint(self.0.len() as u64);
        w.write_all(&n.0)?;
        w.write_all(&self.0)?;
        self.0.clear();
        Ok(())
    }
}

struct Fields<'a> {
    out: &'a mut Out,
    last: i64,
}

impl Fields<'_> {
    fn at(&mut self, n: i64) -> &mut Out {
        self.out.uint((n - self.last) as u64);
        self.last = n;
        self.out
    }

    fn int(&mut self, n: i64, v: i64) {
        if v != 0 {
            self.at(n).int(v);
        }
    }

    fn bytes(&mut self, n: i64, v: &[u8]) {
        if !v.is_empty() {
            self.at(n).bytes(v);
        }
    }
}

enum Kind<'a> {
    Struct(&'a [(&'a str, i64)]),
    List(i64),
    Map(i64, i64),
    Opaque,
}

/// Says what a type is made of.
fn describe(w: &mut impl Write, id: i64, name: &str, kind: Kind) -> io::Result<()> {
    let mut o = Out::default();
    o.int(-id);
    o.fields(|f| {
        let common = |o: &mut Out| {
            o.fields(|f| {
                f.bytes(0, name.as_bytes());
                f.int(1, id);
            });
        };
        let n = match kind {
            Kind::List(_) => 1,
            Kind::Struct(_) => 2,
            Kind::Map(..) => 3,
            Kind::Opaque => 4,
        };
        f.at(n).fields(|f| {
            common(f.at(0));
            match kind {
                Kind::List(of) => f.int(1, of),
                Kind::Map(k, v) => {
                    f.int(1, k);
                    f.int(2, v);
                }
                Kind::Struct(l) => f.at(1).list(l, |o, (name, id)| {
                    o.fields(|f| {
                        f.bytes(0, name.as_bytes());
                        f.int(1, *id);
                    });
                }),
                Kind::Opaque => {}
            }
        });
    });
    o.message(w)
}

fn describe_all(w: &mut impl Write) -> io::Result<()> {
    use Kind::*;
    describe(
        w,
        STOCK,
        "Stock",
        Struct(&[("Station", STRING), ("Main", STRING), ("Began", TIME), ("Reels", REELS), ("Files", FILES), ("Lives", LIVES), ("Marks", MOMENTS), ("Note", BYTES)]),
    )?;
    describe(w, TIME, "Time", Opaque)?;
    describe(w, REELS, "map[string]*carry.Reel", Map(STRING, REEL))?;
    describe(w, REEL, "Reel", Struct(&[("Head", STRING), ("Titled", STRING), ("Before", PIECES), ("Pieces", PIECES), ("Opens", OPENS), ("Marks", INTS)]))?;
    describe(w, PIECES, "[]carry.Piece", List(PIECE))?;
    describe(w, PIECE, "Piece", Struct(&[("At", INT), ("Data", BYTES), ("Title", STRING)]))?;
    describe(w, OPENS, "map[int][]uint8", Map(INT, BYTES))?;
    describe(w, INTS, "[]int", List(INT))?;
    describe(w, FILES, "[]carry.File", List(FILE))?;
    describe(w, FILE, "File", Struct(&[("Path", STRING), ("Type", STRING), ("From", INT), ("Until", INT), ("Mark", INT), ("Data", BYTES)]))?;
    describe(w, LIVES, "map[string][][]uint8", Map(STRING, VOICE))?;
    describe(w, VOICE, "[][]uint8", List(BYTES))?;
    describe(w, MOMENTS, "[]time.Duration", List(INT))
}

/// Seconds between the first year and 1970.
const YEARS: i64 = 62_135_596_800;

fn write_time(t: Time) -> [u8; 15] {
    let ms = t.millis();
    let mut b = [0; 15];
    b[0] = 1;
    b[1..9].copy_from_slice(&(ms.div_euclid(1000) + YEARS).to_be_bytes());
    b[9..13].copy_from_slice(&((ms.rem_euclid(1000) * 1_000_000) as u32).to_be_bytes());
    b[13..].copy_from_slice(&(-1i16).to_be_bytes()); // UTC
    b
}

fn read_time(b: &[u8]) -> Option<Time> {
    let s = i64::from_be_bytes(b.get(1..9)?.try_into().ok()?) - YEARS;
    let n = u32::from_be_bytes(b.get(9..13)?.try_into().ok()?) as i64;
    Some(Time::from_millis(s * 1000 + n / 1_000_000))
}

fn write_piece(o: &mut Out, p: &Piece) {
    o.fields(|f| {
        f.int(0, p.at);
        f.bytes(1, &p.data);
        f.bytes(2, p.title.as_bytes());
    });
}

fn write_reel(o: &mut Out, r: &Reel) {
    o.fields(|f| {
        f.bytes(0, r.head.as_bytes());
        f.bytes(1, r.titled.as_bytes());
        for (n, l) in [(2, &r.before), (3, &r.pieces)] {
            if !l.is_empty() {
                f.at(n).list(l, write_piece);
            }
        }
        if !r.opens.is_empty() {
            f.at(4).map(&r.opens, |o, k, v| {
                o.int(*k);
                o.bytes(v);
            });
        }
        if !r.marks.is_empty() {
            f.at(5).list(&r.marks, |o, n| o.int(*n));
        }
    });
}

fn write_stock(o: &mut Out, s: &Stock) {
    o.fields(|f| {
        f.bytes(0, s.station.as_bytes());
        f.bytes(1, s.main.as_bytes());
        f.at(2).bytes(&write_time(s.began));
        if !s.reels.is_empty() {
            f.at(3).map(&s.reels, |o, k, r| {
                o.bytes(k.as_bytes());
                write_reel(o, r);
            });
        }
        if !s.files.is_empty() {
            f.at(4).list(&s.files, |o, x| {
                o.fields(|f| {
                    f.bytes(0, x.path.as_bytes());
                    f.bytes(1, x.kind.as_bytes());
                    f.int(2, x.from);
                    f.int(3, x.until);
                    f.int(4, x.mark);
                    f.bytes(5, &x.data);
                });
            });
        }
        if !s.lives.is_empty() {
            f.at(5).map(&s.lives, |o, k, v| {
                o.bytes(k.as_bytes());
                o.list(v, |o, b| o.bytes(b));
            });
        }
        if !s.marks.is_empty() {
            f.at(6).list(&s.marks, |o, n| o.int(*n));
        }
        f.bytes(7, &s.note);
    });
}

/// Writes one.
pub fn write(w: &mut impl Write, s: &Stock) -> io::Result<()> {
    describe_all(w)?;
    let mut o = Out::default();
    o.int(STOCK);
    write_stock(&mut o, s);
    o.message(w)
}

/// Writes them all.
pub fn write_all<'a>(w: &mut impl Write, all: impl ExactSizeIterator<Item = &'a Stock>) -> io::Result<()> {
    describe(w, STOCKS, "[]*carry.Stock", Kind::List(STOCK))?;
    describe_all(w)?;
    let mut o = Out::default();
    o.int(STOCKS);
    o.uint(0);
    o.uint(all.len() as u64);
    all.for_each(|s| write_stock(&mut o, s));
    o.message(w)
}

// ------------------------------------------------------------ reading

/// Nobody has this much to say at once.
const LONGEST: u64 = 1 << 30;

fn broken(what: &str) -> io::Error {
    io::Error::new(io::ErrorKind::InvalidData, what)
}

#[derive(Clone, Debug)]
enum Type {
    Struct(Vec<(String, i64)>),
    List(i64),
    Map(i64, i64),
    Opaque,
}

/// Anything that somebody wrote.
#[derive(Debug)]
enum Value {
    Number(i64),
    Bytes(Vec<u8>),
    Struct(HashMap<String, Value>),
    List(Vec<Value>),
    Map(Vec<(Value, Value)>),
}

struct In<'a> {
    b: &'a [u8],
    types: &'a HashMap<i64, Type>,
}

impl In<'_> {
    fn take(&mut self, n: usize) -> io::Result<&[u8]> {
        let (a, b) = self.b.split_at_checked(n).ok_or_else(|| broken("it ends too early"))?;
        self.b = b;
        Ok(a)
    }

    fn uint(&mut self) -> io::Result<u64> {
        let first = self.take(1)?[0];
        if first < 128 {
            return Ok(first as u64);
        }
        let n = first.wrapping_neg() as usize;
        if n > 8 {
            return Err(broken("not a number"));
        }
        Ok(self.take(n)?.iter().fold(0, |v, b| v << 8 | *b as u64))
    }

    fn int(&mut self) -> io::Result<i64> {
        let u = self.uint()?;
        Ok(if u & 1 == 1 { !((u >> 1) as i64) } else { (u >> 1) as i64 })
    }

    /// How many things follow: each of them takes at least a byte.
    fn count(&mut self) -> io::Result<usize> {
        Some(self.uint()? as usize).filter(|n| *n <= self.b.len()).ok_or_else(|| broken("too many"))
    }

    fn bytes(&mut self) -> io::Result<Vec<u8>> {
        let n = self.count()?;
        Ok(self.take(n)?.to_vec())
    }

    fn fields(&mut self, fields: &[(String, i64)], deep: usize) -> io::Result<HashMap<String, Value>> {
        let (mut all, mut at) = (HashMap::new(), -1);
        loop {
            match self.uint()? {
                0 => return Ok(all),
                n => at += n as i64,
            }
            let (name, id) = usize::try_from(at).ok().and_then(|n| fields.get(n)).ok_or_else(|| broken("a field that is not there"))?;
            let v = self.value(*id, deep)?;
            all.insert(name.clone(), v);
        }
    }

    fn value(&mut self, id: i64, deep: usize) -> io::Result<Value> {
        if deep > 12 {
            return Err(broken("too deep"));
        }
        Ok(match id {
            1 | 3 => Value::Number(self.uint()? as i64),
            INT => Value::Number(self.int()?),
            BYTES | STRING => Value::Bytes(self.bytes()?),
            _ => match self.types.get(&id).ok_or_else(|| broken("a type that nobody described"))? {
                Type::Struct(l) => Value::Struct(self.fields(l, deep + 1)?),
                Type::List(of) => Value::List((0..self.count()?).map(|_| self.value(*of, deep + 1)).collect::<io::Result<_>>()?),
                Type::Map(k, v) => Value::Map((0..self.count()?).map(|_| Ok((self.value(*k, deep + 1)?, self.value(*v, deep + 1)?))).collect::<io::Result<_>>()?),
                Type::Opaque => Value::Bytes(self.bytes()?),
            },
        })
    }
}

impl Value {
    fn number(self) -> i64 {
        if let Value::Number(n) = self { n } else { 0 }
    }

    fn bytes(self) -> Vec<u8> {
        if let Value::Bytes(b) = self { b } else { vec![] }
    }

    fn text(self) -> String {
        String::from_utf8_lossy(&self.bytes()).into_owned()
    }

    fn list<T>(self, each: impl FnMut(Value) -> T) -> Vec<T> {
        if let Value::List(l) = self { l.into_iter().map(each).collect() } else { vec![] }
    }

    fn map<K: Ord, T>(self, mut each: impl FnMut(Value, Value) -> (K, T)) -> BTreeMap<K, T> {
        if let Value::Map(l) = self { l.into_iter().map(|(k, v)| each(k, v)).collect() } else { BTreeMap::new() }
    }

    /// Takes a field. What was zero is not there.
    fn take(&mut self, name: &str) -> Value {
        let found = if let Value::Struct(m) = self { m.remove(name) } else { None };
        found.unwrap_or(Value::Number(0))
    }
}

/// The types that describe the others.
fn language() -> HashMap<i64, Type> {
    let f = |l: &[(&str, i64)]| Type::Struct(l.iter().map(|(n, t)| (n.to_string(), *t)).collect());
    HashMap::from([
        (16, f(&[("Array", 17), ("List", 19), ("Struct", 20), ("Map", 23), ("Gob", 24), ("Binary", 24), ("Text", 24)])),
        (17, f(&[("Common", 18), ("Elem", INT), ("Len", INT)])),
        (18, f(&[("Name", STRING), ("Id", INT)])),
        (19, f(&[("Common", 18), ("Elem", INT)])),
        (20, f(&[("Common", 18), ("Field", 22)])),
        (21, f(&[("Name", STRING), ("Id", INT)])),
        (22, Type::List(21)),
        (23, f(&[("Common", 18), ("Key", INT), ("Elem", INT)])),
        (24, f(&[("Common", 18)])),
    ])
}

fn type_of(mut v: Value) -> io::Result<Type> {
    let mut of = |k: &str| Some(v.take(k)).filter(|x| matches!(x, Value::Struct(_)));
    if let Some(mut x) = of("Struct") {
        return Ok(Type::Struct(x.take("Field").list(|mut f| (f.take("Name").text(), f.take("Id").number()))));
    }
    if let Some(mut x) = of("List").or_else(|| of("Array")) {
        return Ok(Type::List(x.take("Elem").number()));
    }
    if let Some(mut x) = of("Map") {
        return Ok(Type::Map(x.take("Key").number(), x.take("Elem").number()));
    }
    ["Gob", "Binary", "Text"].into_iter().find_map(of).map(|_| Type::Opaque).ok_or_else(|| broken("a type without a description"))
}

/// Reads one value, whatever it is.
fn read(r: &mut impl Read) -> io::Result<Value> {
    let mut types = language();
    loop {
        let mut first = [0; 9];
        r.read_exact(&mut first[..1])?;
        let more = if first[0] < 128 { 0 } else { first[0].wrapping_neg() as usize };
        if more > 8 {
            return Err(broken("not a number"));
        }
        r.read_exact(&mut first[1..1 + more])?;
        let none = HashMap::new();
        let long = In { b: &first[..1 + more], types: &none }.uint()?;
        if long > LONGEST {
            return Err(broken("too long"));
        }
        let mut b = vec![];
        if r.take(long).read_to_end(&mut b)? as u64 != long {
            return Err(io::ErrorKind::UnexpectedEof.into());
        }
        let mut i = In { b: &b, types: &types };
        let id = i.int()?;
        if id >= 0 {
            if !matches!(types.get(&id), Some(Type::Struct(_))) {
                i.uint()?; // a zero
            }
            return i.value(id, 0);
        }
        let t = type_of(i.value(16, 0)?)?;
        types.insert(-id, t);
    }
}

fn piece_of(mut v: Value) -> Piece {
    Piece { at: v.take("At").number(), data: v.take("Data").bytes(), title: v.take("Title").text() }
}

fn reel_of(mut v: Value) -> Reel {
    Reel {
        head: v.take("Head").text(),
        titled: v.take("Titled").text(),
        before: v.take("Before").list(piece_of),
        pieces: v.take("Pieces").list(piece_of),
        opens: v.take("Opens").map(|k, v| (k.number(), v.bytes())),
        marks: v.take("Marks").list(Value::number),
    }
}

fn file_of(mut v: Value) -> File {
    File {
        path: v.take("Path").text(),
        kind: v.take("Type").text(),
        from: v.take("From").number(),
        until: v.take("Until").number(),
        mark: v.take("Mark").number(),
        data: v.take("Data").bytes(),
    }
}

fn stock_of(mut v: Value) -> Stock {
    Stock {
        station: v.take("Station").text(),
        main: v.take("Main").text(),
        began: read_time(&v.take("Began").bytes()).unwrap_or_default(),
        reels: v.take("Reels").map(|k, v| (k.text(), reel_of(v))),
        files: v.take("Files").list(file_of),
        lives: v.take("Lives").map(|k, v| (k.text(), v.list(Value::bytes))),
        marks: v.take("Marks").list(Value::number),
        note: v.take("Note").bytes(),
    }
}

/// Reads one.
pub fn read_one(r: &mut impl Read) -> io::Result<Stock> {
    Ok(stock_of(read(r)?))
}

/// Reads them all.
pub fn read_all(r: &mut impl Read) -> io::Result<Vec<Stock>> {
    Ok(read(r)?.list(stock_of))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn example() -> Stock {
        let piece = |at: i64, n: usize, title: &str| Piece { at, data: vec![n as u8; n], title: title.into() };
        let reel = Reel {
            head: "HTTP/1.0 200 OK\r\n\r\n".into(),
            titled: String::new(),
            before: vec![piece(-250_000_000, 3, "Before")],
            pieces: vec![piece(0, 300, ""), piece(250_000_000, 70_000, "Città – Perché")],
            opens: BTreeMap::from([(0, vec![1, 2, 3]), (1, vec![])]),
            marks: vec![1],
        };
        Stock {
            station: "demo".into(),
            main: "demo/radio.mp3".into(),
            began: Time::from_millis(1_798_800_000_123),
            reels: BTreeMap::from([("demo/radio.mp3".into(), reel), ("demo/empty".into(), Reel::default())]),
            files: vec![File { path: "/hls/demo/live.m3u8".into(), kind: "text/plain".into(), from: -5, until: 7_000_000_000, mark: 130_001, data: b"#EXTM3U".to_vec() }],
            lives: BTreeMap::from([("7".into(), vec![vec![9; 200], vec![], vec![8; 2]])]),
            marks: vec![250_000_000, i64::MAX / 2],
            note: br#"{"station":1}"#.to_vec(),
        }
    }

    #[test]
    fn what_goes_comes_back() {
        let mut b = vec![];
        write(&mut b, &example()).unwrap();
        assert_eq!(read_one(&mut &b[..]).unwrap(), example());
        let all = [example(), Stock::default(), example()];
        let mut b = vec![];
        write_all(&mut b, all.iter()).unwrap();
        assert_eq!(read_all(&mut &b[..]).unwrap(), all);
        let mut none = vec![];
        write_all(&mut none, [].iter()).unwrap();
        assert!(read_all(&mut &none[..]).unwrap().is_empty());
        for cut in [0, 1, 50, b.len() / 2, b.len() - 1] {
            assert!(read_all(&mut &b[..cut]).is_err(), "{cut}");
        }
    }

    /// Written by the carrier of 1.11: see `livetest/gob`.
    #[test]
    fn what_go_writes() {
        let b = include_bytes!("../test/go.gob");
        assert_eq!(read_all(&mut &b[..]).unwrap(), [example(), Stock { station: "b".into(), began: example().began, ..Default::default() }]);
    }

    #[test]
    fn who_arrives_finds_the_right_piece() {
        let s = example();
        let r = &s.reels["demo/radio.mp3"];
        assert_eq!((r.at(-1), r.at(1), r.at(SECOND)), (0, 1, 2));
        assert_eq!((r.opening(0), r.opening(1)), (&[][..], &[][..]));
        assert_eq!(Reel { opens: BTreeMap::from([(0, vec![5])]), ..Default::default() }.opening(4), [5]);
        assert!(s.about("/listen/demo/x") && s.about("/hls/demo/a") && s.about("/demo/radio.mp3") && !s.about("/listen/demo2/x") && !s.about("/"));
        assert_eq!(s.length(), 500_000_000);
        assert_eq!(s.voice("7", 44100, SECOND / 30).len(), 2);
        assert!(s.voice("8", 44100, 0).is_empty());
    }

    use crate::stock::SECOND;
}
