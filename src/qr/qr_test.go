package qr

import (
	"bytes"
	"strings"
	"testing"
)

func TestURLFitsVersion2(t *testing.T) {
	u := URL("https://canter.wedding/", "K7M2QX")
	if u != "HTTPS://CANTER.WEDDING/RSVP/K7M2QX" {
		t.Fatalf("URL: %q", u)
	}
	if n, err := Size(u); err != nil || n != 25 {
		t.Errorf("size %d (want 25, version 2), %v", n, err)
	}
	svg, err := SVG(u)
	if err != nil || !strings.HasPrefix(svg, "<svg") || !strings.Contains(svg, `viewBox="0 0 33 33"`) {
		t.Errorf("svg: %v %.80s", err, svg)
	}
	png, err := PNG(u)
	if err != nil || !bytes.HasPrefix(png, []byte("\x89PNG")) {
		t.Errorf("png: %v", err)
	}
}
