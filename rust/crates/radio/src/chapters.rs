//! The chapters of an episode, proposed from its words. There is no model that understands them: a chapter begins where the words change,
//! all the more after a pause or a song, and takes its name from the words that are said there more than anywhere else. It is a first draft
//! for a person to put right.

use crate::clips::Transcript;
use crate::words::{after_cuts, bare, ideogram};
use crate::{Result, refuse};
use data::{Chapter, Cut, Episode};
use files::Mark;
use serde::Serialize;
use std::collections::{HashMap, HashSet};
use std::sync::LazyLock;

/// Letters: what comes after them is mostly the ending.
const STEM: usize = 6;
/// How much better the words have to fit for one more chapter: with more, the chapters are fewer.
const COST: f64 = 0.85;
const MOST: usize = 40;

/// What is proposed for an episode.
#[derive(Clone, Debug, Default, PartialEq, Serialize)]
pub struct Draft {
    pub title: String,
    pub description: String,
    pub chapters: Vec<Chapter>,
}

/// They say nothing of a subject, by language. Only those of four letters or more: the shorter ones never count.
#[rustfmt::skip]
const EMPTY_WORDS: [(&str, &str); 6] = [
    ("en", "about actually after again also always another anyone anything anyway april around august away back basically because been before being \
        best better between both call called calls came come comes coming could days december didn doesn doing done down each enough even \
        evening ever every everybody everyone everything everywhere february find finds first found friday from give goes going gonna good \
        goodbye great hand have having hello here hers himself hour hours idea into itself january july june just keep kind know last least less \
        like likes listen listeners listening literally little long look looking lots made make makes many march maybe mean means might minute \
        minutes monday month months more morning most much must myself need never next nice night nothing november october often okay once ones \
        only open other others ours over people person play played playing plays please probably quite rather ready really right said same \
        saturday saying says second seem seems seen september several shall should since some somebody someone something sometimes soon start \
        started still stories story stuff such sunday sure take talk talking tell than thank thanks that their them then there these they thing \
        things think this those though three through thursday time times today together told tomorrow tonight took true tuesday turn turned \
        under until upon used very want wanted wants ways wednesday week weeks welcome well went were what whatever when where wherever which \
        while whole whom whose will with within without word words would write wrote yeah year years yesterday your yours yourself"),
    ("it", "abbia abbiamo adesso agli agosto alcune alcuni alla alle allo allora almeno altra altre altri altro anche ancora andare anni anno appena \
        aprile arriva arrivare arrivato ascolta ascoltare ascoltate ascoltatori ascolto assolutamente avendo avere avete aveva avevano avuto \
        bella bello bene benvenuti buona buonasera buongiorno capito casa caso cento cerca certo chiama chiamano ciao cinquanta cinque cioe come \
        comunque cosa cose cosi credere credo dalla dalle dallo davvero degli della delle dello dentro detto deve devi devo dice dicembre \
        diciamo dico dicono dieci dire domani domenica dopo dove dovrebbe dunque ecco entro erano esatto esempio essere fanno fare fatto \
        febbraio finche fine fino forse fosse fuori gennaio gente giorni giorno giovedi gira giugno giusto grande grazie hanno ieri infatti \
        inizio insieme insomma invece loro luglio lunedi magari maggio mano martedi marzo mattina meglio meno mentre mercoledi mese mesi mettere \
        mezzo minuti minuto modo molta molte molti molto nella nelle nello nessun nessuno niente nostra nostre nostri nostro notte nove novembre \
        nulla oggi ogni oltre oppure ore ormai otto ottobre ovviamente parlare parliamo parola parole parte pensare penso perche percio pero \
        persone piace poche pochi poco possiamo posso possono potrebbe praticamente prima primo probabilmente proprio puoi qualche qualcosa \
        qualcuno quale quali quando quanto quaranta quarto quasi quattro quella quelle quelli quello questa queste questi questo quindi sabato \
        salve sanno sapete sara saranno scritto scrive secondo sempre sentire sentite sento senza sera serve servono sette settembre settimana \
        settimane siamo siete solo sono soprattutto sotto spesso stamattina stanno stare stasera stata state stati stato stessa stesso storia \
        sulla sulle sullo tanta tante tanti tanto trasmissione trenta troppo trovare trovato tutta tutte tutti tutto ultima ultimo vado vanno \
        vede vedere vediamo venerdi venire venti venuto veramente verso viene vogliamo voglio volta volte vostra vostro vuole"),
    ("es", "abril ademas agosto ahora algo alguien alguna algunas alguno algunos antes aquel aqui aunque bien buenas bueno buenos cada casi como \
        cosas cuando cuanto decir dentro desde despues dice dicen diciembre dijo domingo donde durante ella ellas ellos enero entonces entre \
        eran esta estaba estamos estan estar estas este esto estos estoy febrero gracias hace hacen hacer hacia hasta hola igual jueves julio \
        junio luego lunes martes marzo mayo mejor menos mientras miercoles misma mismo momento mucha muchas mucho muchos nada nadie nosotros \
        noviembre nuestra nuestro nueva nuevo nunca octubre otra otras otro otros para parece pero poder porque puede pueden pues quien quiere \
        sabado sabe sabemos segun septiembre sera sido siempre sigue sino sobre somos tambien tampoco tanto tenemos tener tiene tienen todas \
        todavia todo todos tres usted vamos veces verdad viernes vosotros"),
    ("fr", "ainsi alors aout apres assez aujourd aussi autre autres avant avec avez avoir avons avril beaucoup bien bonjour cela celle celui ceux \
        chaque chose choses comme comment contre dans decembre deja depuis derriere deux devant dimanche dire disait dois donc elle elles encore \
        enfin entre etaient etait etes etre faire fait fallait faut fevrier fois font janvier jeudi juillet juin juste leur leurs lors lundi \
        maintenant mais mardi mars meme memes merci mercredi mieux moins moment notre nous novembre octobre parce parle parler parmi pendant \
        personne petit petite peut peuvent peux plus plusieurs plutot pour pourquoi pouvoir premier presque puis quand quel quelle quelque \
        quelques quoi rien samedi sans septembre sera seulement soit sommes sont sous souvent sujet tous tout toute toutes tres trop vendredi \
        vers veut voici voila voir votre vous vraiment"),
    ("de", "aber alle allem allen aller alles also andere anderen april auch august bald beim bereits besser bist dabei dafur damit danach dann \
        darauf darum dass deine denn dezember dienstag donnerstag dort durch eben eigentlich eine einem einen einer eines einfach einmal etwa \
        etwas euch eure februar freitag ganz genau gerade gesagt gibt gleich gute guten haben habt hallo hast hatte hatten heute hier ihnen ihre \
        ihrem ihren immer januar jede jeder jedes jetzt juli juni kann kannst kein keine konnen konnte leute mache machen macht marz mehr mein \
        meine mich mittwoch montag morgen muss mussen nach naturlich nicht nichts noch november oder ohne oktober samstag schon sehr sein seine \
        seit selbst september sich sind sogar sollte sondern sonntag uber unser unsere unter viel viele vielen vielleicht waren warum weil \
        weiter welche wenn werden wieder will wird wirklich wollen worden wurde wurden zeit zwar zwischen"),
    ("pt", "abril agora agosto ainda algum alguma alguns antes apenas aquela aquele aqui assim bastante cada coisa coisas comigo depois desde deste \
        dezembro dizer dois domingo eles embora entao entre essa esse esta estamos estao estar este estou fazem fazer fevereiro foram gente hoje \
        isso isto janeiro julho junho junto lado maio maior mais marco melhor menos mesma mesmo muita muitas muito muitos nada nenhum nessa \
        nesse nossa nosso novembro nunca obrigado onde ontem outra outras outro outros outubro para pela pelo pode podem pois porque posso pouca \
        pouco quais qual qualquer quando quanto quarta quase quem quer quinta sabado sabe segunda sempre sendo sera seria setembro sexta sobre \
        tambem tanto temos tenho terca tinha toda todas todo todos tudo vamos vezes voce voces"),
];

static EMPTY: LazyLock<HashMap<&str, HashSet<&str>>> = LazyLock::new(|| EMPTY_WORDS.iter().map(|(l, w)| (*l, w.split_whitespace().collect())).collect());

/// How a word counts: without accents and ending. Nothing when it says nothing.
fn term(w: &str, empty: Option<&HashSet<&str>>) -> Option<String> {
    if w.chars().count() < 4 || empty.is_some_and(|e| e.contains(w)) {
        return None;
    }
    let t: String = w.chars().take(STEM).collect();
    t.chars().any(char::is_alphabetic).then_some(t)
}

/// A sentence, as the search for the chapters sees it.
struct Talk<'a> {
    from: f64,
    to: f64,
    text: &'a str,
    /// As they were said.
    words: Vec<String>,
    /// Of each word.
    terms: Vec<Option<String>>,
    /// Where words have no spaces between them: they tell where the subject changes, but are no name for it.
    pairs: Vec<String>,
    /// Seconds without words before it, songs included.
    rest: f64,
}

impl Talk<'_> {
    fn all(&self) -> impl Iterator<Item = &str> {
        self.terms.iter().flatten().chain(&self.pairs).map(|s| &**s)
    }
}

fn talks(t: &Transcript) -> Vec<Talk<'_>> {
    let (mut out, mut end, empty): (Vec<Talk>, _, _) = (vec![], 0.0, EMPTY.get(&*t.language));
    for p in &t.phrases {
        if p.music && !out.is_empty() {
            continue; // what is sung is not a subject
        }
        let mut x = Talk { from: p.from, to: p.to, text: &p.text, rest: p.from - end, words: vec![], terms: vec![], pairs: vec![] };
        end = p.to;
        let mut before = None;
        // "l'aglio" is two words: a name can begin with the second.
        for w in p.text.replace('\'', "' ").replace('’', "’ ").split_whitespace() {
            for b in bare(w).split_whitespace() {
                if b.starts_with(ideogram) {
                    // Two characters next to each other are the nearest thing to a word.
                    if let Some(a) = before.replace(b.to_string()) {
                        x.pairs.push(a + b);
                    }
                    continue;
                }
                x.words.push(w.into());
                x.terms.push(term(b, empty));
                before = None;
            }
        }
        out.push(x);
    }
    out
}

/// Finds where the subject changes, as the first sentence of each chapter. Of all the ways to divide the talk it takes the one in which the
/// words of each piece are the easiest to foresee from the others of the same piece (Utiyama and Isahara, 2001), with a price for each piece
/// that is lower after a pause.
fn borders(l: &[Talk], cost: f64) -> Vec<usize> {
    let n = l.len();
    let mut seen: HashMap<&str, usize> = HashMap::new();
    l.iter().flat_map(Talk::all).for_each(|w| *seen.entry(w).or_default() += 1);
    let mut ids: HashMap<&str, usize> = HashMap::new();
    let mut all = 0;
    let mut sentence = |t: &'_ Talk<'_>| -> Vec<usize> {
        let mut out = vec![];
        for w in t.all() {
            // A word said once ties nothing together.
            if let Some((w, _)) = seen.get_key_value(w).filter(|x| *x.1 > 1) {
                let next = ids.len();
                out.push(*ids.entry(w).or_insert(next));
                all += 1;
            }
        }
        out
    };
    let sentences: Vec<Vec<usize>> = l.iter().map(&mut sentence).collect();
    if all == 0 {
        return vec![0];
    }
    let last = l[n - 1].to;
    let short = (last / 40.0).clamp(20.0, 90.0); // seconds: in an hour, no chapter of less than a minute and a half
    let (k, price) = (ids.len() as f64, f64::from(all).ln() * cost);
    let (mut best, mut from) = (vec![f64::INFINITY; n + 1], vec![0; n + 1]);
    best[0] = 0.0;
    let mut count = vec![0u32; ids.len()];
    for i in 0..n {
        if best[i].is_infinite() {
            continue;
        }
        count.fill(0);
        let (mut size, mut sum, mut open) = (0.0f64, 0.0, price);
        if i > 0 {
            open -= price * (l[i].rest / 12.0).min(0.5);
        }
        for j in i..n {
            for w in &sentences[j] {
                let c = f64::from(count[*w]);
                sum += (c + 1.0) * (c + 2.0).ln() - c * (c + 1.0).ln();
                count[*w] += 1;
                size += 1.0;
            }
            let until = l.get(j + 1).map_or(last, |x| x.from);
            if until - l[i].from < short && !(i == 0 && j == n - 1) {
                continue;
            }
            let c = best[i] + open + size * (size + k).ln() - sum;
            if c < best[j + 1] {
                (best[j + 1], from[j + 1]) = (c, i);
            }
        }
    }
    let (mut out, mut i) = (vec![], n);
    while i > 0 {
        i = from[i];
        out.push(i);
    }
    out.reverse();
    while out.len() > MOST {
        // The weakest go: those with the shortest pause.
        let i = (1..out.len()).min_by(|a, b| l[out[*a]].rest.total_cmp(&l[out[*b]].rest)).unwrap_or(1);
        out.remove(i);
    }
    out
}

/// How often each word is said in each chapter, and in how many of them.
struct Naming<'a> {
    l: &'a [Talk<'a>],
    /// The sentences of each chapter.
    parts: Vec<&'a [Talk<'a>]>,
    said: Vec<HashMap<&'a str, usize>>,
    wide: HashMap<&'a str, usize>,
}

impl<'a> Naming<'a> {
    fn new(l: &'a [Talk<'a>], cuts: &[usize]) -> Naming<'a> {
        let parts: Vec<&[Talk]> = cuts.iter().enumerate().map(|(c, a)| &l[*a..cuts.get(c + 1).copied().unwrap_or(l.len())]).collect();
        let (mut said, mut wide) = (vec![], HashMap::new());
        for p in &parts {
            let mut m: HashMap<&str, usize> = HashMap::new();
            p.iter().flat_map(|s| s.terms.iter().flatten()).for_each(|w| *m.entry(w).or_default() += 1);
            m.keys().for_each(|w| *wide.entry(*w).or_default() += 1);
            said.push(m);
        }
        Naming { l, parts, said, wide }
    }

    /// How much a word belongs to a chapter.
    fn weight(&self, c: usize, w: &str) -> f64 {
        let Some(n) = self.said[c].get(w) else { return 0.0 };
        (1.0 + *n as f64).ln() * (1.0 + self.said.len() as f64 / self.wide[w] as f64).ln()
    }

    /// The words said together that belong to the chapter most of all: at most two groups of them.
    fn name(&self, c: usize) -> Vec<String> {
        struct Group<'a> {
            text: String,
            terms: Vec<&'a str>,
            score: f64,
            n: f64,
        }
        let sign = |c: char| !c.is_alphabetic() && !c.is_numeric();
        let mut found: HashMap<String, Group> = HashMap::new();
        for s in self.parts[c] {
            for i in 0..s.terms.len() {
                if s.terms[i].is_none() {
                    continue;
                }
                let (mut sum, mut g, mut held) = (0.0, vec![], 0);
                for j in i..s.terms.len().min(i + 4) {
                    let Some(w) = s.terms[j].as_deref() else {
                        held += 1;
                        if held > 1 {
                            break; // "garden of roses", not "garden and then the roses"
                        }
                        continue;
                    };
                    sum += self.weight(c, w);
                    if g.contains(&w) {
                        break;
                    }
                    g.push(w);
                    held = 0;
                    let f = found.entry(g.join(" ")).or_insert_with(|| {
                        let text = s.words[i..=j].join(" ").replace("' ", "'").replace("’ ", "’");
                        Group { text: text.trim_matches(sign).into(), terms: g.clone(), score: 0.0, n: 0.0 }
                    });
                    f.n += 1.0;
                    f.score = sum / (g.len() as f64).sqrt() * (1.0 + f.n).ln();
                    if s.words[j].ends_with(['.', ',', ';', ':', '!', '?']) {
                        break; // the next word is of another thing
                    }
                }
            }
        }
        let mut list: Vec<Group> = found.into_values().collect();
        list.sort_by(|a, b| b.score.total_cmp(&a.score).then_with(|| a.text.cmp(&b.text)));
        let first = list.first().map_or(0.0, |f| f.score);
        let (mut out, mut used): (Vec<String>, Vec<&str>) = (vec![], vec![]);
        for f in list {
            if out.len() == 2 || out.len() == 1 && f.score < first / 2.0 {
                break;
            }
            if f.terms.iter().any(|w| used.contains(w)) {
                continue;
            }
            out.push(f.text);
            used.extend(f.terms);
        }
        out
    }

    /// The sentence that says most of each of the longest chapters.
    fn summary(&self) -> String {
        let long = |c: usize| self.parts[c].last().map_or(0.0, |b| b.to - self.parts[c][0].from);
        let mut order: Vec<usize> = (0..self.parts.len()).collect();
        order.sort_by(|a, b| long(*b).total_cmp(&long(*a)));
        order.truncate(3);
        order.sort_unstable();
        let mut out = vec![];
        for c in order {
            let (mut best, mut most) = ("", 0.0);
            for s in self.parts[c] {
                if !(40..=240).contains(&s.text.chars().count()) {
                    continue;
                }
                let (mut sum, mut seen) = (0.0, HashSet::new());
                for w in s.terms.iter().flatten() {
                    if seen.insert(w) {
                        sum += self.weight(c, w);
                    }
                }
                sum /= (s.words.len() as f64 + 5.0).sqrt();
                if sum > most {
                    (best, most) = (s.text, sum);
                }
            }
            if !best.is_empty() {
                out.push(capital(best));
            }
        }
        out.join(" ")
    }
}

fn capital(s: &str) -> String {
    let mut c = s.chars();
    c.next().map(|f| f.to_uppercase().collect::<String>() + c.as_str()).unwrap_or_default()
}

impl Transcript {
    /// Proposes the chapters, a title and a description. `many` is -1 for fewer chapters and 1 for more. There are none when it is all one
    /// subject.
    pub fn draft(&self, many: i32) -> Draft {
        let (mut d, l) = (Draft::default(), talks(self));
        if l.is_empty() {
            return d;
        }
        let cuts = borders(&l, COST * 1.6f64.powi(-many));
        let (x, mut title) = (Naming::new(&l, &cuts), vec![]);
        for (c, a) in cuts.iter().enumerate() {
            let at = if c > 0 { x.l[*a].from.floor() } else { 0.0 }; // a moment before the first word
            let n = x.name(c);
            title.extend(n.first().filter(|_| title.len() < 3).cloned());
            d.chapters.push(Chapter { at, title: capital(&n.join(", ")) });
        }
        if cuts.len() < 2 {
            d.chapters.clear();
        }
        (d.title, d.description) = (capital(&title.join(", ")), x.summary());
        d
    }
}

/// The chapters to publish: in order, and not beyond the end of the sound.
pub fn marks(e: &Episode) -> Vec<Chapter> {
    e.chapters.iter().filter(|c| e.length == 0.0 || c.at < e.length).cloned().collect()
}

pub(crate) fn file_marks(e: &Episode) -> Vec<Mark> {
    marks(e).into_iter().map(|c| Mark { at: c.at, title: c.title }).collect()
}

/// Whether the chapters of an episode are also inside its file: only an MP3 has a place for them that every app reads.
pub fn in_file(e: &Episode, file: &str) -> bool {
    !e.chapters.is_empty() && crate::either(&e.mime, files::mime(file)) == "audio/mpeg"
}

/// What the file of an episode begins with when it has its chapters, and how many of its own bytes that takes the place of. `first` are the
/// first ten bytes of the file. Nothing when it has to stay as it is.
pub fn front(e: &Episode, first: &[u8]) -> Option<(Vec<u8>, u64)> {
    files::chapters_front(first, &file_marks(e), e.length)
}

/// Puts the chapters in order, and says what is wrong with them.
pub fn checked(mut l: Vec<Chapter>, length: f64) -> Result<Vec<Chapter>> {
    if l.len() > 100 {
        refuse!("too_many_chapters");
    }
    l.sort_by(|a, b| a.at.total_cmp(&b.at));
    let mut last = f64::NEG_INFINITY;
    for c in &mut l {
        c.title = c.title.split_whitespace().collect::<Vec<_>>().join(" ");
        if c.title.is_empty() || c.title.chars().count() > 200 {
            refuse!("give_each_chapter_a_title");
        }
        if c.at.is_nan() || c.at < 0.0 || length > 0.0 && c.at >= length {
            refuse!("a_chapter_begins_after_the_end");
        }
        if c.at - last < 1.0 {
            refuse!("two_chapters_begin_together");
        }
        last = c.at;
    }
    Ok(l)
}

/// For the apps that only read the description.
pub(crate) fn list(l: &[Chapter]) -> String {
    let line = |c: &Chapter| {
        let s = c.at as u64;
        let hours = if s >= 3600 { format!("{}:", s / 3600) } else { String::new() };
        format!("{hours}{:02}:{:02} {}", s / 60 % 60, s % 60, c.title)
    };
    l.iter().map(line).collect::<Vec<_>>().join("\n")
}

/// Whether somebody already wrote some times by hand.
pub(crate) fn has_times(s: &str) -> bool {
    s.as_bytes().windows(4).any(|w| matches!(w, [b'0'..=b'9', b':', b'0'..=b'5', b'0'..=b'9']))
}

/// Follows the sound when other pieces of the same recording are taken out.
pub(crate) fn moved(l: &[Chapter], old: &[Cut], now: &[Cut]) -> Vec<Chapter> {
    let mut out: Vec<Chapter> = vec![];
    for c in l {
        let at = old.iter().fold(c.at, |at, x| if at >= x[0] { at + x[1] - x[0] } else { at });
        let at = after_cuts(at, now).unwrap_or_else(|x| x);
        if out.last().is_none_or(|b| at - b.at >= 1.0) {
            out.push(Chapter { at, title: c.title.clone() });
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::clips::Phrase;
    use film::short::Word;

    const TALKS: [(&str, &str); 4] =
        [("en", include_str!("talks/en1.txt")), ("en", include_str!("talks/en2.txt")), ("it", include_str!("talks/it1.txt")), ("it", include_str!("talks/it2.txt"))];

    /// A transcript of a made-up episode, at the pace people talk. The lines with a # are its real chapters.
    fn read((language, text): (&str, &str), pause: f64) -> (Transcript, Vec<Chapter>) {
        let (mut x, mut at, mut real) = (Transcript { language: language.into(), ..Default::default() }, 0.0, vec![]);
        for l in text.lines().map(str::trim) {
            if let Some(h) = l.strip_prefix("# ") {
                if !real.is_empty() {
                    at += pause;
                }
                real.push(Chapter { at, title: h.into() });
                continue;
            }
            let mut p = Phrase { from: at, text: l.into(), ..Default::default() };
            for w in l.split_whitespace() {
                p.words.push(Word { from: at, to: at + 0.3, text: w.into() });
                at += 0.38;
            }
            p.to = at;
            x.phrases.push(p);
            at += 0.4;
        }
        x.length = at;
        (x, real)
    }

    #[test]
    fn a_draft_of_the_chapters() {
        for pause in [0.0, 3.0] {
            // Also when nobody takes a breath between one subject and the next.
            let (mut found, mut all, mut right, mut proposed) = (0, 0, 0, 0);
            for t in TALKS {
                let (x, real) = read(t, pause);
                let d = x.draft(0);
                let near = |l: &[Chapter], at: f64| l[1..].iter().any(|c| (c.at - at).abs() < 30.0);
                (all, proposed) = (all + real.len() - 1, proposed + d.chapters.len() - 1);
                found += real[1..].iter().filter(|c| near(&d.chapters, c.at)).count();
                right += d.chapters[1..].iter().filter(|c| near(&real, c.at)).count();
                assert!(d.chapters[0].at == 0.0 && !d.chapters[0].title.is_empty() && !d.title.is_empty() && d.description.len() > 80, "{d:?}");
            }
            println!("with {pause} seconds of pause: {found} of {all} found, {right} of {proposed} right");
            assert!(found * 10 >= all * 8 && right * 10 >= proposed * 8, "worse than it was");
        }
    }

    #[test]
    fn names_of_the_chapters() {
        let (mut x, _) = read(TALKS[2], 0.0);
        let d = x.draft(0);
        let got: String = d.chapters.iter().map(|c| format!("{}; ", c.title)).collect();
        for w in ["Sciopero", "otografia", "Aglio", "oncerto"] {
            assert!(got.contains(w), "no {w} in {got}"); // without the article that is stuck to it
        }
        assert!(x.draft(-1).chapters.len() <= d.chapters.len() && x.draft(1).chapters.len() >= d.chapters.len());
        x.phrases.truncate(5);
        let one = x.draft(0);
        assert!(one.chapters.is_empty() && !one.title.is_empty(), "{one:?}");
        assert_eq!(Transcript::default().draft(0), Draft::default());
    }

    #[test]
    fn chapters_in_order() {
        let c = |at: f64, title: &str| Chapter { at, title: title.into() };
        for l in [vec![c(1.0, " ")], vec![c(4000.0, "x")], vec![c(5.0, "x"), c(5.5, "y")], vec![c(-1.0, "x")], vec![c(f64::NAN, "x")]] {
            assert!(checked(l.clone(), 4000.0).is_err(), "{l:?}");
        }
        let l = checked(vec![c(3725.0, "End "), c(0.0, "Start"), c(61.4, "Middle")], 4000.0).unwrap();
        assert_eq!(list(&l), "00:00 Start\n01:01 Middle\n1:02:05 End");
        let now = moved(&l, &[[10.0, 20.0]], &[[0.0, 5.0], [70.0, 80.0]]); // 61.4 was at 71.4 of the recording
        assert!(now.len() == 3 && now[1].at == 65.0 && now[2].at == 3720.0, "{now:?}");
        let e = Episode { chapters: l, length: 100.0, ..Default::default() }; // a shorter sound took its place
        assert_eq!(marks(&e).len(), 2);
        assert!(has_times("At 1:05 we begin") && !has_times("The score was 3:8, at 12: x"));
    }
}
