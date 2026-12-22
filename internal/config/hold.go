package config

import (
	"encoding/json"
	"errors"
	"os"
)

// Hold is the version kyro update vX.Y.Z or --previous put here to stay, in
// update-hold.json: nothing newer is said or installed until a plain kyro
// update. It is a file of its own because Kyro Code up to v0.1.73 drops
// what it does not know from settings.json and update.json.
type Hold struct {
	Version string `json:"version"`
	// SetOff: the Updates setting was turned off with the hold, for a
	// version that knows no hold; Updates is what it was.
	SetOff  bool   `json:"set_off,omitempty"`
	Updates string `json:"updates,omitempty"`
}

func holdFile() string { return Path("update-hold.json") }

// HeldVersion is the version held, "" for none.
func HeldVersion() string { return readHold().Version }

func readHold() Hold {
	var h Hold
	if b, err := readShared(holdFile()); err == nil && json.Unmarshal(b, &h) != nil {
		h = Hold{}
	}
	return h
}

// HoldVersion holds version v. With off, for a version that knows no hold,
// it also turns the Updates setting off, which every version follows.
func HoldVersion(v string, off bool) error {
	h := Hold{Version: v}
	if old := readHold(); old.SetOff { // from one hold to the next
		h.SetOff, h.Updates = true, old.Updates
	}
	if off && !h.SetOff && Exists() {
		s, err := Load()
		if err != nil {
			return err
		}
		if s.Updates != "off" {
			h.SetOff, h.Updates = true, s.Updates
		}
	}
	b, _ := json.MarshalIndent(h, "", "  ")
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	if err := writeAtomic(holdFile(), append(b, '\n'), 0o600); err != nil {
		return err
	}
	if off && h.SetOff {
		return setUpdates("", "off")
	}
	return nil
}

// EndHold lets go of the version held, if there is one, and gives Updates
// back what it was before, unless it was chosen anew since.
func EndHold() error {
	h := readHold()
	if h.SetOff && Exists() {
		if err := setUpdates("off", h.Updates); err != nil {
			return err
		}
	}
	if err := removeFile(holdFile()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// setUpdates changes the Updates setting on file, where it is from ("" for
// whatever it is).
func setUpdates(from, to string) error {
	s, err := Load()
	if err != nil {
		return err
	}
	if from != "" && s.Updates != from {
		return nil
	}
	s.Updates = to
	return s.Save()
}
