// Package match answers "do I already have this?": it reads a release-style name,
// recognizes the library's own studios, performers and dates in it, and ranks the
// scenes it might be. fork: the search bar in Falcon's extension (internal/falcon/match_handler.go).
//
// Nothing depends on brackets or positions: "[Studio] Performer - Title (date)"
// and "studio.yy.mm.dd.performer.title" go through the same steps.
package match

// Library is what Rank searches: a snapshot of Stash's scenes and names.
type Library struct {
	Studios    []Studio
	Performers []Performer
	Scenes     []Scene
}

type Studio struct {
	ID       int
	ParentID int // 0: none
	Name     string
	Aliases  []string // aliases, and the domains of its home-page URLs
}

type Performer struct {
	ID      int
	Name    string
	Aliases []string
}

type Scene struct {
	ID           int
	Title        string
	Code         string
	Date         string // YYYY-MM-DD, or ""
	StudioID     int
	PerformerIDs []int
	Files        []File // primary first
}

type File struct {
	Basename string
	Size     int64
	Height   int
}
