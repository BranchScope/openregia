package model

// Panel is how somebody wants their own control panel. Nothing in it: as it comes.
type Panel struct {
	Home *PanelHome `json:"home,omitempty"` // the first page. nil: the usual one
	Menu []string   `json:"menu,omitempty"` // the pages that are not in the menu
	Tour string     `json:"tour,omitempty"` // the guided tour: where they left it, or "no" when it does not have to be offered
}

// PanelHome are the blocks of the first page: across it, and in its two columns. Off are those that are not there: what a new
// version adds is in none of the four, and the page decides.
type PanelHome struct {
	Wide  []string `json:"wide"`
	Left  []string `json:"left"`
	Right []string `json:"right"`
	Off   []string `json:"off"`
}
