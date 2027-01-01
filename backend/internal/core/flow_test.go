package core

import (
	"math/rand"
	"testing"
)

func TestHear(t *testing.T) {
	c := newCurve("episode", "", 600)
	c.hear([][2]float64{{0, 600}})             // everything
	c.hear([][2]float64{{0, 130}})             // two minutes and a bit
	c.hear([][2]float64{{0, 50}, {300, 595}})  // skips to the middle, and gets to the end
	c.hear([][2]float64{{0, 100}, {115, 590}}) // fifteen seconds forward
	if c.In[0] != 4 || c.In[5] != 1 || c.Out[2] != 1 || c.Out[0] != 1 || sum(c.Out) != 2 {
		t.Errorf("in %v, out %v", c.In, c.Out)
	}
	if c.Here[0] != 4 || c.Here[1] != 3 || c.Here[3] != 2 || c.Here[6] != 3 {
		t.Errorf("here %v", c.Here)
	}
}

func sum(l []int) (n int) {
	for _, x := range l {
		n += x
	}
	return n
}

// Two hours with nothing special have no moments, nearly always; a real loss is found.
func TestCurveTurns(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	quiet, found := 0, 0
	for range 400 {
		c := newCurve("air", "", 7200)
		c.People = 300
		for m := range c.Here {
			c.Here[m] = 200
			for range 200 {
				if r.Float64() < .01 {
					c.Out[m]++
				}
				if r.Float64() < .01 {
					c.In[m]++
				}
			}
		}
		if c.turns(); len(c.Moments) == 0 {
			quiet++
		}
		c.Out[50] += 14
		if c.turns(); len(c.Moments) > 0 && c.Moments[0].Minute == 50 && c.Moments[0].Lost {
			found++
		}
	}
	t.Logf("nothing said about %d quiet shows out of 400, and the minute with 14 more found in %d", quiet, found)
	if quiet < 340 || found < 340 {
		t.Error("it sees what is not there, or not what is")
	}
	c := newCurve("air", "", 600)
	c.People, c.Here[3], c.Out[4] = 12, 12, 9
	if c.turns(); !c.Few || len(c.Moments) > 0 {
		t.Error("with twelve people it talks")
	}
}

func TestSay(t *testing.T) {
	c := newCurve("air", "", 300)
	c.say(&Transcript{Phrases: []Phrase{{From: 0, To: 5, Text: "Before"}, {From: 70, To: 75, Text: "Good evening"}, {From: 80, To: 90, Text: "everybody"}, {From: 130, To: 170, Text: "la la", Music: true}}}, -60)
	if c.Words[0] != "Good evening everybody" || c.Words[1] != "la la" || len(c.Talk) != 1 || c.Talk[0] != [2]int{10, 30} {
		t.Errorf("%q %v", c.Words, c.Talk)
	}
}
