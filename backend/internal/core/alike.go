package core

import "strings"

// Words are the words of a text as people look for them: without accents, signs and capitals.
func Words(s string) []string { return strings.Fields(string(bare(nil, s))) }

// Alike says from 0 to 1 how well a name answers the words that were written. A word that is not there in any way makes it 0.
func Alike(words []string, name string) float64 {
	l := Words(name)
	if len(words) == 0 || len(l) == 0 {
		return 0
	}
	sum := 0.0
	for _, w := range words {
		best := 0.0
		for _, x := range l {
			best = max(best, wordLike(w, x))
		}
		if best == 0 {
			return 0
		}
		sum += best
	}
	// The name that says only that comes before the one that also says something else.
	return sum / float64(len(words)) * (0.9 + 0.1*min(1, float64(len(words))/float64(len(l))))
}

// wordLike is how much a word of a name is the one that was written, also when it is not finished, or has a letter or two wrong.
func wordLike(w, x string) float64 {
	if w == x {
		return 1
	}
	if strings.HasPrefix(x, w) {
		return 0.75 + 0.2*float64(len(w))/float64(len(x))
	}
	a, b := []rune(w), []rune(x)
	if len(a) > 2 && strings.Contains(x, w) {
		return 0.5
	}
	most := mistakes(len(a))
	if most == 0 || len(b) < len(a)-most {
		return 0
	}
	n := astray(a, b[:min(len(b), len(a)+most)])
	if n > most {
		return 0
	}
	return 0.55 - 0.15*float64(n)
}

// mistakes is how many wrong letters are forgiven in a word: in a short one they would make it another word.
func mistakes(letters int) int {
	switch {
	case letters < 4:
		return 0
	case letters < 8:
		return 1
	}
	return 2
}

// astray counts the letters changed, missing, added or swapped with the next. What follows in b does not count: the word may not be finished.
func astray(a, b []rune) int {
	var old []int
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		next := make([]int, len(b)+1)
		next[0] = i
		for j := 1; j <= len(b); j++ {
			wrong := 1
			if a[i-1] == b[j-1] {
				wrong = 0
			}
			next[j] = min(row[j]+1, next[j-1]+1, row[j-1]+wrong)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				next[j] = min(next[j], old[j-2]+1)
			}
		}
		old, row = row, next
	}
	best := row[0]
	for _, n := range row {
		best = min(best, n)
	}
	return best
}

// Shards are the parts of a word to ask the database for when the whole word is nowhere: with one letter wrong, one of them is still right.
func Shards(word string) []string {
	r := []rune(word)
	if mistakes(len(r)) == 0 {
		return []string{word}
	}
	m := len(r) / 2
	swapped := append([]rune{}, r...)
	swapped[m-1], swapped[m] = swapped[m], swapped[m-1]
	return []string{string(r[:m]), string(r[m:]), string(swapped)}
}
