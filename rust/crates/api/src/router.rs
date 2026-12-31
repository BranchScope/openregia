//! Finds who answers to an address. `{name}` stands for a piece of it, `{name...}` for all the rest. What is written in full comes first.

use std::collections::HashMap;

pub struct Router<T> {
    root: Node,
    all: Vec<(Vec<String>, T)>, // the names of the pieces, and who answers
}

#[derive(Default)]
struct Node {
    named: HashMap<String, Node>,
    any: Option<Box<Node>>,
    here: HashMap<&'static str, usize>,
    rest: HashMap<&'static str, usize>,
}

pub type Pieces = Vec<(String, String)>;

impl<T> Default for Router<T> {
    fn default() -> Self {
        Router { root: Node::default(), all: vec![] }
    }
}

impl<T> Router<T> {
    pub fn add(&mut self, method: &'static str, path: &str, who: T) {
        let (mut at, mut names, mut rest) = (&mut self.root, vec![], false);
        for p in path.trim_start_matches('/').split('/') {
            match p.strip_prefix('{').and_then(|p| p.strip_suffix('}')) {
                Some(n) => match n.strip_suffix("...") {
                    Some(n) => {
                        names.push(n.to_string());
                        rest = true;
                        break;
                    }
                    None => {
                        names.push(n.to_string());
                        at = at.any.get_or_insert_default();
                    }
                },
                None => at = at.named.entry(p.to_string()).or_default(),
            }
        }
        let to = if rest { &mut at.rest } else { &mut at.here };
        assert!(to.insert(method, self.all.len()).is_none(), "{method} {path} twice");
        self.all.push((names, who));
    }

    pub fn find(&self, method: &str, path: &str) -> Option<(&T, Pieces)> {
        let parts: Vec<&str> = path.trim_start_matches('/').split('/').collect();
        let mut got = vec![];
        let at = walk(&self.root, method, &parts, &mut got).or_else(|| {
            got.clear();
            if method == "HEAD" { walk(&self.root, "GET", &parts, &mut got) } else { None }
        })?;
        let (names, who) = &self.all[at];
        let clear = |s: String| percent_encoding::percent_decode_str(&s).decode_utf8_lossy().into_owned();
        Some((who, names.iter().cloned().zip(got.into_iter().map(clear)).collect()))
    }
}

fn walk(n: &Node, method: &str, parts: &[&str], got: &mut Vec<String>) -> Option<usize> {
    let Some((first, more)) = parts.split_first() else { return n.here.get(method).copied() };
    if let Some(x) = n.named.get(*first)
        && let Some(i) = walk(x, method, more, got)
    {
        return Some(i);
    }
    if let Some(x) = n.any.as_ref().filter(|_| !first.is_empty()) {
        got.push(first.to_string());
        if let Some(i) = walk(x, method, more, got) {
            return Some(i);
        }
        got.pop();
    }
    let i = n.rest.get(method).copied()?;
    got.push(parts.join("/"));
    Some(i)
}

#[test]
fn addresses() {
    let mut r = Router::default();
    for (i, (m, p)) in
        [("GET", "/a/{id}"), ("GET", "/a/new"), ("POST", "/a/new/{x}/z"), ("GET", "/a/{name}/y"), ("PUT", "/a/{id}"), ("GET", "/l/{s}/{m...}"), ("GET", "/l/{s}")]
            .iter()
            .enumerate()
    {
        r.add(m, p, i);
    }
    for (m, p, want) in [
        ("GET", "/a/1", Some((0, "1"))),
        ("GET", "/a/new", Some((1, ""))),
        ("PUT", "/a/new", Some((4, "new"))),
        ("POST", "/a/new/2/z", Some((2, "2"))),
        ("GET", "/a/new/y", Some((3, "new"))),
        ("HEAD", "/a/a%20b", Some((0, "a b"))),
        ("GET", "/l/r/one/two.mp3", Some((5, "r|one/two.mp3"))),
        ("GET", "/l/r", Some((6, "r"))),
        ("GET", "/l/r/", Some((5, "r|"))),
        ("DELETE", "/a/1", None),
        ("GET", "/a", None),
        ("GET", "/a/", None),
    ] {
        let got = r.find(m, p).map(|(i, l)| (*i, l.into_iter().map(|x| x.1).collect::<Vec<_>>().join("|")));
        assert_eq!(got, want.map(|(i, s)| (i, s.to_string())), "{m} {p}");
    }
}
