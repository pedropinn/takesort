package sonymeta

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testXML = `<NonRealTimeMeta xmlns="urn:sony" lastUpdate="2026"><Device manufacturer="Sony" modelName="ZV-E10"/><AcquisitionRecord><Item name="CaptureGammaEquation" value="s-log3-cine"/></AcquisitionRecord></NonRealTimeMeta>`

func TestVerify(t *testing.T) {
	for _, tc := range []struct {
		name, embedded string
		valid          bool
	}{
		{"same", testXML, true},
		{"formatting", strings.ReplaceAll(strings.ReplaceAll(testXML, `manufacturer="Sony" modelName="ZV-E10"`, `modelName="ZV-E10" manufacturer="Sony"`), "><", ">\n  <"), true},
		{"namespace alias", `<NonRealTimeMeta xmlns:s="urn:sony" xmlns="urn:sony" lastUpdate="2026"><s:Device modelName="ZV-E10" manufacturer="Sony"/><AcquisitionRecord><Item value="s-log3-cine" name="CaptureGammaEquation"/></AcquisitionRecord></NonRealTimeMeta>`, true},
		{"missing field", strings.ReplaceAll(testXML, ` modelName="ZV-E10"`, ""), false},
		{"different gamma", strings.ReplaceAll(testXML, "s-log3-cine", "rec709"), false},
		{"missing XML", "video only", false},
		{"truncated", strings.TrimSuffix(testXML, "</NonRealTimeMeta>"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			xml := filepath.Join(root, "clip.xml")
			mp4 := filepath.Join(root, "clip.mp4")
			if err := os.WriteFile(xml, []byte(testXML), 0600); err != nil {
				t.Fatal(err)
			}
			// Cross a streaming buffer boundary.
			content := strings.Repeat("x", (128<<10)-7) + tc.embedded + "tail"
			if err := os.WriteFile(mp4, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			err := Verify(context.Background(), xml, mp4)
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, err=%v", tc.valid, err)
			}
			got, _ := os.ReadFile(mp4)
			if string(got) != content {
				t.Fatal("video changed")
			}
		})
	}
}
func TestVerifyCancelledAndMalformed(t *testing.T) {
	root := t.TempDir()
	xml := filepath.Join(root, "clip.xml")
	mp4 := filepath.Join(root, "clip.mp4")
	if err := os.WriteFile(xml, []byte(testXML), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mp4, []byte(testXML), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if Verify(ctx, xml, mp4) == nil {
		t.Fatal("cancellation ignored")
	}
	for _, bad := range []string{"", testXML + testXML, strings.Repeat("x", Limit+1), "<!DOCTYPE x>" + testXML} {
		if err := os.WriteFile(xml, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if Verify(context.Background(), xml, mp4) == nil {
			t.Fatal("invalid XML accepted")
		}
	}
}
