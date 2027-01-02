package api

import (
	"regexp"

	"openregia/internal/model"
)

var panelName = regexp.MustCompile(`^[a-z0-9][a-z0-9/-]{0,39}$`)

// goodPanel keeps only short lists of names in somebody's control panel: the server never reads them, it gives them back.
func goodPanel(p *model.Panel) bool {
	lists := [][]string{p.Menu}
	if p.Tour != "" {
		lists = append(lists, []string{p.Tour})
	}
	if h := p.Home; h != nil {
		lists = append(lists, h.Wide, h.Left, h.Right, h.Off)
	}
	for _, l := range lists {
		if len(l) > 100 {
			return false
		}
		for _, x := range l {
			if !panelName.MatchString(x) {
				return false
			}
		}
	}
	return true
}
