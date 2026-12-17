package classifier

import "testing"

func TestSonyInputClassification(t *testing.T) {
	for _, tc := range []struct {
		path string
		kind FileType
	}{
		{"card/PRIVATE/M4ROOT/SUB/C0024S03.MP4", Proxy},
		{`card\private\m4root\sub\C0024S03.mp4`, Proxy},
		{"PRIVATE/M4ROOT/CLIP/C0024.MP4", Video},
		{"PRIVATE/M4ROOT/THMBNL/C0024T01.JPG", Trash},
		{"DCIM/100MSDCF/DSC0001.JPG", PhotoJPEG},
		{"DCIM/100MSDCF/DSC0001.ARW", PhotoRAW},
		{"SUB/other.mp4", Video},
		{"THMBNL/photo.jpg", PhotoJPEG},
		{"PRIVATE/M4ROOT/CLIP/C0024M01.XML", Unknown},
	} {
		if got := ClassifyInput(tc.path); got != tc.kind {
			t.Errorf("%s: %v != %v", tc.path, got, tc.kind)
		}
	}
}
