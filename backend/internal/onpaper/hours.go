package onpaper

import (
	"fmt"
	"strconv"
	"strings"
)

// hours puts the hours of the week, from 0 to 167, in a line for each day: "7-9, 14" is from seven to half past nine and all that
// begins at two in the afternoon.
func hours(l []int) Tree {
	var on [168]bool
	for _, h := range l {
		if h >= 0 && h < 168 {
			on[h] = true
		}
	}
	t := Tree{}
	for d, name := range days {
		var parts []string
		for h := 0; h < 24; h++ {
			if !on[d*24+h] {
				continue
			}
			from := h
			for h < 23 && on[d*24+h+1] {
				h++
			}
			if s := strconv.Itoa(from); h > from {
				parts = append(parts, s+"-"+strconv.Itoa(h))
			} else {
				parts = append(parts, s)
			}
		}
		if parts != nil {
			t = append(t, Pair{name, strings.Join(parts, ", ")})
		}
	}
	return t
}

// hoursOf is the way back, for one day.
func hoursOf(day int, s string) ([]int, error) {
	var out []int
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		a, b, two := strings.Cut(p, "-")
		from, e1 := strconv.Atoi(strings.TrimSpace(a))
		to := from
		var e2 error
		if two {
			to, e2 = strconv.Atoi(strings.TrimSpace(b))
		}
		if e1 != nil || e2 != nil || from < 0 || to > 23 || to < from {
			return nil, fmt.Errorf("hours %q", p)
		}
		for h := from; h <= to; h++ {
			out = append(out, day*24+h)
		}
	}
	return out, nil
}
