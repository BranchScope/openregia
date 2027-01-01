//! Quizzes: a question on air, answers from the page and from the comments of the lives, and a winner. One at a time.

use crate::{App, Engine, Result, one_line, refuse, short};
use data::{Quiz, QuizAnswer, Time};
use film::Comment;
use serde::Serialize;
use std::sync::Arc;
use unicode_normalization::UnicodeNormalization;
use unicode_normalization::char::is_combining_mark;

/// Seconds the video shows who won.
const RESULT: f64 = 45.0;
/// Days after which who answered, and how to reach them, is forgotten.
const KEPT: i64 = 30;

/// The one that is open, or the last one closed while its result is shown.
#[derive(Default)]
pub(crate) struct Asked {
    read: bool,
    quiz: Option<Quiz>,
}

/// What the listeners know about it: never the answer before the end, and never how to reach somebody.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct PublicQuiz {
    pub id: i64,
    pub question: String,
    pub choices: Vec<String>,
    pub prize: String,
    pub mode: String,
    pub contact: bool,
    pub open: bool,
    pub closes_at: Option<Time>,
    pub answer: String,
    pub winner: String,
}

impl From<Quiz> for PublicQuiz {
    fn from(q: Quiz) -> PublicQuiz {
        let open = q.status == "open";
        PublicQuiz {
            answer: q.answers.into_iter().next().filter(|_| !open).unwrap_or_default(),
            winner: q.winner.filter(|_| !open).map(|w| w.name).unwrap_or_default(),
            id: q.id,
            question: q.question,
            choices: q.choices,
            prize: q.prize,
            mode: q.mode,
            contact: q.contact,
            open,
            closes_at: q.closes_at,
        }
    }
}

/// Puts a quiz in order before it is saved.
pub fn check_quiz(q: &mut Quiz) -> Result<()> {
    let list = |l: &[String], most: usize| -> Vec<String> { l.iter().map(|s| short(&one_line(s), 120)).filter(|s| !s.is_empty()).take(most).collect() };
    (q.question, q.prize) = (short(q.question.trim(), 300), short(q.prize.trim(), 200));
    (q.choices, q.answers) = (list(&q.choices, 4), list(&q.answers, 20));
    q.minutes = q.minutes.clamp(0, 7 * 24 * 60);
    if q.mode != "first" {
        q.mode = "draw".into();
    }
    if q.question.is_empty() {
        refuse!("write_the_question");
    }
    if q.choices.len() == 1 {
        refuse!("a_choice_needs_at_least_two");
    }
    if q.mode == "first" && q.answers.is_empty() {
        refuse!("without_an_answer_only_a_draw");
    }
    if !q.choices.is_empty() && !q.answers.iter().all(|a| guessed(&q.choices, a)) {
        refuse!("the_answer_is_not_among_the_choices");
    }
    Ok(())
}

impl Engine {
    /// The one that is open, or that has just closed.
    pub async fn quiz(&self) -> Option<Quiz> {
        let mut z = self.asked.lock().await;
        if !z.read {
            // After a restart it goes on.
            if let Ok(q) = self.app.db.one("WHERE station_id = $1 AND status = 'open' ORDER BY id DESC", &[&self.id]).await {
                *z = Asked { read: true, quiz: q };
            }
        }
        z.quiz.clone().filter(|q| q.status == "open" || q.closed_at.is_some_and(|t| t.ago() < RESULT))
    }

    pub async fn public_quiz(&self) -> Option<PublicQuiz> {
        self.quiz().await.map(PublicQuiz::from)
    }

    async fn set_quiz(&self, q: Quiz) {
        *self.asked.lock().await = Asked { read: true, quiz: Some(q) };
        self.app.bus.tell(self.id, "quiz", &self.public_quiz().await, true);
        self.refresh_video();
    }

    /// Asks the question.
    pub async fn open_quiz(&self, q: &mut Quiz) -> Result<()> {
        if self.quiz().await.is_some_and(|x| x.status == "open") {
            refuse!("another_quiz_is_open");
        }
        let now = Time::now();
        q.status = "open".into();
        (q.opened_at, q.closes_at) = (Some(now), (q.minutes > 0).then(|| now.plus(q.minutes as f64 * 60.0)));
        (q.closed_at, q.winner_id, q.winner, q.passed) = (None, None, None, vec![]);
        let tx = self.app.db.begin().await?;
        tx.run("DELETE FROM quiz_answers WHERE quiz_id = $1", &[&q.id]).await?; // asked again: it starts over
        tx.save(q).await?;
        tx.commit().await?;
        self.set_quiz(q.clone()).await;
        Ok(())
    }

    /// Takes the answer of somebody. True: they won, which is known at once only when the first right one wins. Otherwise they wait for the
    /// end. None: they had already answered.
    pub async fn guess(self: &Arc<Self>, id: i64, mut a: QuizAnswer) -> Result<Option<bool>> {
        let Some(q) = self.quiz().await.filter(|q| q.status == "open" && (id == 0 || q.id == id) && q.closes_at.is_none_or(|t| t > Time::now())) else {
            refuse!("the_quiz_is_closed")
        };
        (a.quiz_id, a.created_at) = (q.id, Time::now());
        (a.text, a.name, a.contact) = (short(&one_line(&a.text), 200), short(&one_line(&a.name), 60), short(&one_line(&a.contact), 120));
        if a.text.is_empty() {
            refuse!("write_your_answer");
        }
        a.right = q.answers.is_empty() || guessed(&q.answers, &a.text);
        match self.app.db.insert(&mut a).await {
            Err(data::Error::Taken(_)) => return Ok(None),
            r => r?,
        }
        if a.right && q.mode == "first" {
            let won = self.close_quiz(q.id).await.is_ok_and(|w| w.winner_id == Some(a.id));
            return Ok(Some(won));
        }
        self.app.bus.tell(self.id, "quiz-answers", &(), false);
        Ok(Some(false))
    }

    /// Ends it and finds the winner.
    pub async fn close_quiz(self: &Arc<Self>, id: i64) -> Result<Quiz> {
        let db = &self.app.db;
        // Of two that arrive together, only one goes on.
        let sql = "UPDATE quizzes SET status = 'closed', closed_at = $3 WHERE id = $1 AND station_id = $2 AND status = 'open'";
        let mine = db.run(sql, &[&id, &self.id, &Time::now()]).await? > 0;
        let mut q: Quiz = db.get(id).await?.ok_or(crate::Error::Missing)?;
        if !mine {
            self.app.quiz_winner(&mut q).await?;
            return Ok(q);
        }
        let drawn = self.draw_winner(&mut q).await;
        // It is over even if the winner could not be found: for that there is "draw another one".
        self.set_quiz(q.clone()).await;
        let e = self.clone();
        tokio::spawn(async move {
            tokio::time::sleep(base::time::seconds(RESULT + 1.0)).await;
            if e.quiz().await.is_none() {
                e.app.bus.tell(e.id, "quiz", &(), true);
                e.refresh_video();
            }
        });
        drawn.map(|()| q)
    }

    /// Picks another winner, when the first one does not answer.
    pub async fn draw_again(&self, q: &mut Quiz) -> Result<()> {
        if q.status != "closed" {
            refuse!("the_quiz_is_still_open");
        }
        self.draw_winner(q).await
    }

    /// Gives the prize to the first who guessed, or to one of them by lot. Whoever already won and did not answer is out.
    async fn draw_winner(&self, q: &mut Quiz) -> Result<()> {
        let mut ids: Vec<i64> = self.app.db.list("SELECT id FROM quiz_answers WHERE quiz_id = $1 AND \"right\" ORDER BY id", &[&q.id]).await?;
        q.passed.extend(q.winner_id);
        ids.retain(|id| !q.passed.contains(id));
        if ids.is_empty() {
            if !q.passed.is_empty() {
                refuse!("nobody_else_answered_right");
            }
            return Ok(());
        }
        // Nobody must be able to foresee a prize.
        let n = if q.mode == "draw" { lot(ids.len())? } else { 0 };
        q.winner_id = Some(ids[n]);
        self.app.quiz_winner(q).await?;
        self.app.db.update(q, &["winner_id", "passed"]).await?;
        Ok(())
    }

    /// A comment may be an answer. What does not look like one stays a comment.
    pub(crate) async fn quiz_from_chat(self: &Arc<Self>, platform: &str, author: &str, said: &str) {
        let Some(q) = self.quiz().await.filter(|q| q.chat && q.status == "open") else { return };
        let mut text = said.trim();
        if !q.choices.is_empty() {
            if let Some(n) = crate::next_vote::chat_vote(text)
                && let Some(c) = q.choices.get(n - 1)
            {
                text = c;
            }
            if !guessed(&q.choices, text) {
                return;
            }
        } else if !q.answers.is_empty() && !guessed(&q.answers, text) {
            return; // they can try again: in a chat people talk about it
        }
        let a = QuizAnswer { who: format!("{platform} {author}"), name: author.into(), text: text.into(), place: platform.into(), ..Default::default() };
        let _ = self.guess(q.id, a).await;
    }

    /// How the video shows it. The question stays for a while, then comes back every minute: it covers a part of the picture.
    pub(crate) async fn quiz_card(&self, now: Time) -> Option<Comment> {
        let q = self.quiz().await.filter(|q| q.video)?;
        if q.status == "open" {
            let since = now.since(q.opened_at?);
            if since > 40.0 && since % 60.0 > 20.0 {
                return None;
            }
            let label = if q.chat { "quiz_answer_in_the_comments" } else { "quiz_answer_on_the_page" };
            let choices: String = q.choices.iter().enumerate().map(|(i, c)| format!("  {}. {c}", i + 1)).collect();
            return Some(Comment { author: self.app.t(label, &[]), text: q.question + &choices });
        }
        let end = match &q.winner {
            Some(w) => self.app.t("name_wins", &[("name", w.name.clone())]),
            None => self.app.t("nobody_guessed_it", &[]),
        };
        Some(Comment { text: q.answers.first().map(|a| format!("{a}. ")).unwrap_or_default() + &end, author: q.question })
    }
}

impl App {
    /// Fills in who won.
    pub async fn quiz_winner(&self, q: &mut Quiz) -> Result<()> {
        if let Some(id) = q.winner_id
            && let Some(w) = self.db.get::<QuizAnswer>(id).await?
        {
            q.winner = Some(w);
        }
        Ok(())
    }

    /// Closes those whose time is over. It runs every few seconds.
    pub(crate) async fn end_quizzes(&self) {
        for e in self.engines() {
            let over = e.asked.lock().await.quiz.as_ref().filter(|q| q.status == "open" && q.closes_at.is_some_and(|t| t < Time::now())).map(|q| q.id);
            if let Some(id) = over {
                let _ = e.close_quiz(id).await;
            }
        }
    }

    /// Forgets who answered, a month after.
    pub(crate) async fn clean_quizzes(&self) -> Result<()> {
        let sql = "DELETE FROM quiz_answers WHERE quiz_id IN (SELECT id FROM quizzes WHERE status = 'closed' AND closed_at < $1)";
        self.db.run(sql, &[&Time::now().days(-KEPT)]).await?;
        Ok(())
    }
}

/// A number below `n` that nobody can foresee.
fn lot(n: usize) -> Result<usize> {
    let n = n as u64;
    let most = u64::MAX - u64::MAX % n; // what is above would make the first ones a little more likely
    loop {
        let mut b = [0; 8];
        aws_lc_rs::rand::fill(&mut b).map_err(|_| crate::other("no random numbers"))?;
        let x = u64::from_ne_bytes(b);
        if x < most {
            return Ok((x % n) as usize);
        }
    }
}

/// Whether a text contains one of the answers, forgiving accents, capital letters and a slip of the finger.
pub fn guessed(answers: &[String], text: &str) -> bool {
    let said = plain(text);
    if said.is_empty() || said.len() > 40 {
        return false;
    }
    answers.iter().map(|a| plain(a)).filter(|w| !w.is_empty()).any(|want| {
        let whole = want.join(" ");
        said.windows(want.len()).any(|w| alike(&w.join(" "), &whole)) || alike(&said.concat(), &want.concat()) // "wonder wall"
    })
}

/// The words of a text, without anything that changes from one keyboard to another.
pub(crate) fn plain(s: &str) -> Vec<String> {
    let s: String = s.nfd().filter(|c| !is_combining_mark(*c)).nfc().collect::<String>().to_lowercase();
    s.split(|c: char| !c.is_alphanumeric()).filter(|w| !w.is_empty()).map(str::to_string).collect()
}

/// Forgives one wrong letter in a word of five, two in one of ten. Two letters swapped are one mistake. Numbers must be right.
fn alike(a: &str, b: &str) -> bool {
    if a == b {
        return true;
    }
    let (x, y): (Vec<char>, Vec<char>) = (a.chars().collect(), b.chars().collect());
    let most = (y.len() / 5).min(2);
    if most == 0 || x.len().abs_diff(y.len()) > most || b.contains(|c: char| c.is_ascii_digit()) {
        return false;
    }
    let mut d = vec![vec![0; y.len() + 1]; x.len() + 1];
    for (i, row) in d.iter_mut().enumerate() {
        row[0] = i;
    }
    for (j, v) in d[0].iter_mut().enumerate() {
        *v = j;
    }
    for i in 1..=x.len() {
        for j in 1..=y.len() {
            let cost = usize::from(x[i - 1] != y[j - 1]);
            d[i][j] = (d[i - 1][j] + 1).min(d[i][j - 1] + 1).min(d[i - 1][j - 1] + cost);
            if i > 1 && j > 1 && x[i - 1] == y[j - 2] && x[i - 2] == y[j - 1] {
                d[i][j] = d[i][j].min(d[i - 2][j - 2] + 1);
            }
        }
    }
    d[x.len()][y.len()] <= most
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn answers_are_read_with_some_mercy() {
        for (want, said, right) in [
            ("Lucio Dalla", "secondo me lucio dalla!!", true),
            ("Lucio Dalla", "LUCIO DALA", true),
            ("Lucio Dalla", "Lucio Battisti", false),
            ("Perché", "perche", true),
            ("Wonderwall", "wonder wall", true),
            ("1969", "1968", false),
            ("1969", "nel 1969", true),
            ("Mina", "Mona", false),
            ("U2", "gli u2", true),
            ("The Beatles|Beatles", "beatels", true),
            ("東京", "東京", true),
            ("Mina", "", false),
            ("", "x", false),
        ] {
            let l: Vec<String> = want.split('|').map(str::to_string).collect();
            assert_eq!(guessed(&l, said), right, "{want:?} {said:?}");
        }
    }

    #[test]
    fn a_draw_never_goes_out_of_the_list() {
        let mut seen = [0; 3];
        for _ in 0..3000 {
            seen[lot(3).unwrap()] += 1;
        }
        assert!(seen.iter().all(|n| (850..1150).contains(n)), "{seen:?}");
    }

    #[test]
    fn a_quiz_is_put_in_order() {
        let mut q = Quiz {
            question: " Who? ".into(),
            choices: vec!["A one".into(), " ".into(), "B two".into()],
            answers: vec!["b two".into()],
            mode: "x".into(),
            minutes: -4,
            ..Default::default()
        };
        check_quiz(&mut q).unwrap();
        assert_eq!((&*q.question, q.choices.len(), &*q.mode, q.minutes), ("Who?", 2, "draw", 0));
        q.answers = vec!["C".into()];
        assert!(check_quiz(&mut q).is_err());
        (q.answers, q.mode) = (vec![], "first".into());
        assert!(check_quiz(&mut q).is_err(), "the first right one, without knowing what is right");
    }
}
