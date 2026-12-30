package api

import (
	"testing"

	"mcpanel/internal/mc"
)

func TestReadableInventory(t *testing.T) {
	for v, want := range map[string]bool{"1.7.10": false, "1.8.9": true, "1.12.2": true, "26.1": true, "26.3.1": true, "1.13": true, "1.13.2": true, "1.16.5": true, "1.20.1": true, "1.21.1": true, "1.21.4": true, "1.21.5": true, "1.21.10": true, "": false, "2.0": false} {
		if readableInventory(v) != want {
			t.Errorf("%q: want %v", v, want)
		}
	}
}

func TestSlotCommand(t *testing.T) {
	for v, want := range map[string]mc.OldCommand{"1.12.2": mc.ReplaceItemSlot, "1.13": mc.ReplaceItem, "1.16.5": mc.ReplaceItem, "1.17": mc.ItemReplace, "26.1": mc.ItemReplace, "30.0": mc.ItemReplace} {
		if got, known := slotCommand(v); got != want || !known {
			t.Errorf("%q: got %v, want %v", v, got, want)
		}
	}
	for _, v := range []string{"", "24w14a"} {
		if _, known := slotCommand(v); known {
			t.Errorf("%q: an unknown version must not pick a command", v)
		}
	}
}
