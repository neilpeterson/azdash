package render

import "testing"

// TestSetBackground (#111): the UI colors keep their offsets from the
// background, and setting the default back restores them exactly.
func TestSetBackground(t *testing.T) {
	defer SetBackground(Hex("#0c1019"))
	was := []RGB{TipBg, Border, Grid, Cross}
	SetBackground(Hex("#081614"))
	if Bg != Hex("#081614") || Grid == was[2] {
		t.Fatalf("not moved: bg %v grid %v", Bg, Grid)
	}
	if int(Grid.G)-int(Bg.G) != int(was[2].G)-0x10 {
		t.Errorf("grid keeps its offset: %v on %v", Grid, Bg)
	}
	SetBackground(Hex("#0c1019"))
	if got := []RGB{TipBg, Border, Grid, Cross}; got[0] != was[0] || got[1] != was[1] || got[2] != was[2] || got[3] != was[3] {
		t.Errorf("default restored: %v want %v", got, was)
	}
}
