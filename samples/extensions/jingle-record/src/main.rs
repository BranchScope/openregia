//! Plays a jingle when the station has more listeners than ever.

use serde_json::{Value, json};
use std::io::{BufRead, stdin};

/// Reads a line: the first is what has happened, the others are answers.
fn read() -> Value {
    let mut line = String::new();
    stdin().lock().read_line(&mut line).expect("nothing to read");
    serde_json::from_str(&line).unwrap_or_default()
}

/// Asks OpenRegia for something, and waits for the answer.
fn ask(what: Value) -> Value {
    println!("{what}");
    read()
}

fn main() {
    let event = read();
    let now = event["now"]["listeners"]["total"].as_i64().unwrap_or(0);
    let record = event["notes"]["record"].as_i64().unwrap_or(0);
    if now <= record {
        return;
    }
    ask(json!({"remember": {"record": now}}));
    println!("New record: {now} listeners. It was {record}.");

    let (jingle, least) = (&event["settings"]["jingle"], event["settings"]["least"].as_i64().unwrap_or(0));
    if now < least || !jingle.is_number() {
        return;
    }
    let answer = ask(json!({"call": format!("POST /api/stations/{{station}}/media/{jingle}/queue")}));
    if answer["status"] != 200 {
        println!("The jingle did not go: {}", answer["body"]["error"]);
        std::process::exit(1);
    }
}
