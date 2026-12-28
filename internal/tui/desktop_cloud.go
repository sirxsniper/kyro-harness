package tui

import (
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// Kyro Cloud in Kyro Desktop's window: its state for the window (the
// desktop part's cloud: the Settings › Models card and the picker's
// group), and the pictures its calls made in the Pictures tab, beside the
// screenshots but never taken for the proof of the work (they get no
// number).

// madePic is a picture a Kyro Cloud call made, as the mirror carries it:
// its still (the picture itself, or an animation's first frame), the GIF
// it stands for (nil for a still picture), its file and type, and the tool
// that made it.
type madePic struct {
	still, moving *remote.Blob
	path, mime    string
	tool          string
}

// madeRow is what the Pictures tab knows of a made picture besides a
// screenshot's fields: the GIF its still stands for, by its SHA-256.
type madeRow struct {
	moving string
	name   string
}

// madeRows are the made pictures by their still's SHA-256 (a still is the
// same picture whatever session shows it).
var madeRows sync.Map

// deskMade adds the pictures a Kyro Cloud call made (rcMedia), or a
// reopened conversation's calls made (historyMedia), to the Pictures tab:
// with their file and the tool, never paired with the proof screenshots
// (deskPicture pairs a call's pictures with the screenshots the State
// kept: a made picture never takes a screenshot's number). One already
// listed is not listed again (a history read twice).
func (m *model) deskMade(tool string, made []madePic) {
	if m.desk == nil {
		return
	}
	turn := 0
	if tool != "" { // a call of this run, not the history
		turn = len(m.a.Turns())
	}
	listed := map[string]bool{}
	for _, p := range m.desk.pics {
		listed[p.Blob] = true
	}
	for _, p := range made {
		if p.still == nil {
			continue
		}
		sha := p.still.SHA()
		row := madeRow{name: p.still.Name}
		if p.moving != nil {
			row.moving = p.moving.SHA()
		}
		madeRows.Store(sha, row)
		if listed[sha] {
			continue
		}
		listed[sha] = true
		t := tool
		if t == "" {
			t = p.tool
		}
		m.desk.pics = append(m.desk.pics, deskPic{Path: p.path, Blob: sha, Turn: turn, Tool: t, Note: p.still.Alt, At: time.Now().UnixMilli()})
	}
	if over := len(m.desk.pics) - deskPicsMax; over > 0 {
		m.desk.pics = append([]deskPic(nil), m.desk.pics[over:]...)
	}
}

// deskMadeRow marks a Pictures tab row that is a made picture: kind
// "made", and the GIF its still stands for (moving: the viewer plays it).
func deskMadeRow(row map[string]any) {
	sha, _ := row["sha"].(string)
	v, ok := madeRows.Load(sha)
	if !ok {
		return
	}
	r := v.(madeRow)
	row["kind"] = "made"
	if r.moving != "" {
		row["moving"] = r.moving
	}
	if r.name != "" {
		row["name"] = r.name
	}
}

// deskCloud is Kyro Cloud for the window (the desktop part's cloud), as
// the console last said: on (its chat models, pictures, songs, the folder
// files go to, the songs' licence), off for the account or for everyone,
// signed out, a console with a key, not set up, unreachable, or no Kyro
// console at all (the card is hidden). Asked again at the start, after a
// sign-in or out, on /reload and after a call failed (CloudRefresh), so
// the card and the picker's group follow.
func (m *model) deskCloud() map[string]any {
	st := m.cloudSt
	if st.State == "" {
		return map[string]any{"state": "no_console"}
	}
	out := map[string]any{"state": st.State}
	if st.Console != "" {
		out["console"] = st.Console
	}
	if st.Line != "" {
		out["line"] = st.Line
	}
	if len(st.Chat) > 0 {
		out["chat"] = anyStrings(st.Chat)
	}
	if st.Pictures {
		out["pictures"] = true
	}
	if st.Songs {
		out["songs"] = true
	}
	if st.Folder != "" {
		out["folder"] = st.Folder
	}
	if st.Licence != "" {
		out["licence"] = st.Licence
	}
	return out
}
