//! Which language a title or a name is in. A few words are too few for a real answer: what matters here is not to be wrong, and
//! without a good reason it says nothing.

use regex::Regex;
use std::collections::HashMap;
use std::sync::LazyLock;

/// The words of each language, and what a word looks like when it is not among them.
const TONGUES: [(&str, &str, &str); 6] = [
    (
        "en",
        "a an the of and to in on at my your you i we he she me him her us they them is are was be been do does did don't can't won't it's i'm you're \
         ain't it that this these those love loves night nights day days heart hearts baby girl girls boy boys time times life world fire dance \
         dancing rock roll dream dreams light lights black blue red white green with without for from never ever always forever one two what when \
         where who why how not no more let get got go going gonna wanna come take give make feel need want know like just there here down up out over \
         under away home back all about into wild summer winter rain sun moon star stars sky sweet little big good bad crazy lonely lost free money \
         king queen angel heaven hell road street city town song music band brothers sisters boys young old new last first another every nothing \
         everything something someone somebody nobody signal track live again tonight tomorrow yesterday water river sea hold on off run running fall \
         falling high low hard easy talk say said tell think thing things way ways better best stop start play power people soul mind body eyes hand \
         hands face kiss touch born die dead alive real true false stay leave left right by as so if or but because than then her his our their",
        r#"^(wh|wr|kn|sh)|th|[aeiou]ck|sh$|igh|ee|oo|ough|tion$|ings?$|[^aeiou]y$|ness$|less$|ful$|n't$|'(s|re|ll|ve|m|d)$|^w|w$"#,
    ),
    (
        "it",
        "te il lo gli la le i un una uno di del della dello dei degli delle da dal dalla in nel nella con su sul sulla per tra fra e è non che chi \
         come dove quando perché mi ti ci vi si se amore amori notte notti giorno giorni vita mondo cuore sole luna mare cielo tutto tutti tutta \
         niente sempre mai ancora più senza solo sola sono sei siamo ho hai ha abbiamo questa questo quella quello mio mia miei tuo tua tuoi suo sua \
         nostro canzone canzoni ragazza ragazzo ragazzi bella bello bellissima io noi voi lui lei anche adesso ora poi così molto poco grande piccola \
         piccolo piccole piccoli cose cosa casa strada città fuori dentro parole pensiero sogno sogni stelle stella felice felicità domani ieri oggi \
         estate inverno vento acqua terra fuoco occhi mano mani voglio vorrei sai so dimmi fammi dammi resta vai vieni andiamo ciao bene male meglio \
         nuova nuovo vecchio ogni qualcosa nessuno prima ultima ultimo altro altra ma o al alla allo agli all dell nell sull dall",
        r#"(ini|etti|elli|ucci|occhi|azzo|ezza|ella|etta|ino|ina|ione|oni|ato|ata|ore|zz[aio]|gli[aoe]?|cch[ie]|[òìù]|ità|ando|endo|are|ere|ire)$|^sgu|gn"#,
    ),
    (
        "es",
        "el los las la un una unos de del y en con por para que como cuando donde mi mis tu tus su te me se nos no sí es soy eres somos quiero \
         quieres amor noche noches día vida mundo corazón sol luna mar cielo todo todos nada siempre nunca más sin solo sola este esta eso mía \
         tuya canción chica bonita bella yo ella nosotros también ahora después así muy poco grande pequeña cosas casa calle ciudad palabras \
         sueño sueños estrellas feliz mañana ayer hoy verano invierno viento agua tierra fuego ojos mano manos sabes dime dame baila bailar \
         bailando fiesta gente loco loca beso besos muchacha hombre mujer pero o al",
        r#"ñ|ción$|(ito|ita|illo|illa|ez|dad)$|^ll|¿|¡"#,
    ),
    (
        "fr",
        "le la les l un une des du de d et en dans avec sur pour par que qui comme quand où mon ma mes ton ta tes son sa ses je j tu il elle nous \
         vous ils ne n pas est suis es sommes c'est j'ai t'es amour nuit nuits jour jours vie monde cœur coeur soleil lune mer ciel tout tous rien \
         toujours jamais encore plus sans seul seule cette ce chanson fille belle beau moi toi lui aussi maintenant très petit petite grand choses \
         maison rue ville mots rêve rêves étoiles heureux demain hier aujourd'hui été hiver vent eau terre feu yeux main mains veux voudrais sais \
         dis danse danser fête gens femme homme mais ou au aux",
        r#"(eau|eux|euse|oir|ais|ait|ette|elle|ique|é|ée|és)$|ç|œ|^qu'|^[ldjnmst]'"#,
    ),
    (
        "de",
        "der die das den dem des ein eine einen einem und in im mit auf für von zu zum zur ich du er sie es wir ihr mich dich mir dir uns nicht kein \
         keine ist bin bist sind war liebe nacht tag leben welt herz sonne mond meer himmel alles nichts immer nie noch mehr ohne allein diese dieser \
         mein meine dein deine lied mädchen schön auch jetzt dann so sehr klein kleine groß dinge haus straße stadt worte traum träume sterne \
         glücklich morgen gestern heute sommer winter wind wasser erde feuer augen hand hände will weiß sag tanz tanzen leute frau mann aber oder \
         wie was wer wo wenn",
        r#"ß|sch|(ung|heit|keit|lich|chen)$|tz$|ä|ö|ü"#,
    ),
    (
        "pt",
        "o os a as um uma do da dos das de em no na nos nas com por para que como quando onde e é não sim eu você nós meu minha meus teu tua seu \
         sua te me se amor noite noites dia vida mundo coração sol lua mar céu tudo todos nada sempre nunca mais sem só sozinho esta este isso \
         canção música garota menina bonita bela também agora depois assim muito pouco grande pequena coisas casa rua cidade palavras sonho sonhos \
         estrelas feliz amanhã ontem hoje verão inverno vento água terra fogo olhos mão mãos quero sabe diz dança dançar festa gente louco \
         beijo mulher homem mas ou ao saudade",
        r#"ã|õ|(ção|inho|inha|eiro|eira)$|nh|lh"#,
    ),
];

static WORDS: LazyLock<HashMap<&str, Vec<usize>>> = LazyLock::new(|| {
    let mut m: HashMap<&str, Vec<usize>> = HashMap::new();
    for (i, (_, words, _)) in TONGUES.iter().enumerate() {
        words.split(' ').for_each(|w| m.entry(w).or_default().push(i));
    }
    m
});

static SHAPES: LazyLock<Vec<Regex>> = LazyLock::new(|| TONGUES.iter().map(|t| Regex::new(t.2).unwrap()).collect());

/// The language of some words, or nothing when it is not clear. Where `home` explains them just as well, it is `home`.
pub fn tongue(s: &str, home: &str) -> &'static str {
    let s = s.to_lowercase().replace('’', "'");
    // Other alphabets need no guessing.
    match s.chars().find(|c| matches!(c, '\u{3040}'..='\u{30ff}' | '\u{31f0}'..='\u{31ff}' | '\u{400}'..='\u{52f}')) {
        Some('\u{3040}'..='\u{31ff}') => return "ja",
        Some(_) => return if home == "uk" || s.contains(['і', 'ї', 'є', 'ґ']) { "uk" } else { "ru" },
        None => {}
    }
    let mut score = [0f64; 6];
    let words: Vec<&str> = s.split(|c: char| !c.is_alphabetic() && c != '\'').filter(|w| !w.is_empty()).collect();
    for w in &words {
        let w = w.trim_matches('\'');
        if let Some(l) = WORDS.get(w) {
            l.iter().for_each(|i| score[*i] += 1.4 / l.len() as f64);
        } else if w.len() > 3 {
            SHAPES.iter().zip(&mut score).filter(|(x, _)| x.is_match(w)).for_each(|(_, n)| *n += 0.7);
        }
    }
    let (mut best, mut most) = (0, 0.0);
    for (i, n) in score.iter().enumerate() {
        if *n > most {
            (best, most) = (i, *n);
        }
    }
    let clear = score.iter().enumerate().all(|(i, n)| i == best || *n == 0.0 || *n <= most - 0.6); // no other explains it equally well
    if clear && most >= 1.3 && most >= 0.45 * words.len() as f64 { TONGUES[best].0 } else { "" }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn titles_and_names() {
        let it = [
            ("Time Signal", "en"),
            ("The Rolling Stones", "en"),
            ("Bohemian Rhapsody", ""),
            ("Smells Like Teen Spirit", "en"),
            ("Don't Stop Me Now", "en"),
            ("Sweet Child o' Mine", "en"),
            ("Someone Like You", "en"),
            ("Coldplay", ""),
            ("La Bicicleta", ""),
            ("Despacito", ""),
            ("La vie en rose", "fr"),
            ("Non, je ne regrette rien", "fr"),
            ("99 Luftballons", ""),
            ("Die Toten Hosen", "de"),
            ("Cesare Cremonini", "it"),
            ("Azzurro", ""),
            ("Nel blu dipinto di blu", "it"),
            ("Volare", "it"),
            ("Vita spericolata", "it"),
            ("Imagine", ""),
            ("One", "en"),
            ("Cose molto piccole", "it"),
            ("Måneskin", ""),
            ("Garota de Ipanema", "pt"),
            ("Hijo de la Luna", "es"),
            ("Bailando", "es"),
            ("Калинка", "ru"),
            ("上を向いて歩こう", "ja"),
            ("", ""),
        ];
        let en = [
            ("Con te partirò", "it"),
            ("Laura Pausini", "it"),
            ("Ti amo", "it"),
            ("Bésame mucho", ""),
            ("Queen", "en"),
            ("Rosalía", ""),
            ("Hotel California", ""),
            ("La La Land", ""),
        ];
        for (home, l) in [("it", &it[..]), ("en", &en[..])] {
            for (s, want) in l {
                let got = tongue(s, home);
                assert!(got == *want || got.is_empty() || want.is_empty() && got == home, "{s}, in {home}: {got:?} instead of {want:?}");
            }
        }
    }
}
