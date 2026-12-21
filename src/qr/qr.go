// Package qr makes the RSVP QR codes printed on each invitation.
package qr

import (
	"fmt"
	"strings"

	"rsc.io/qr"
)

// URL is a household's RSVP link as the QR code holds it: upper case, so it
// fits QR's compact alphanumeric mode (version 2, 25×25, at level M). The
// site serves /rsvp/<code> case-insensitively, and host names ignore case.
func URL(base, code string) string {
	return strings.ToUpper(strings.TrimRight(base, "/") + "/rsvp/" + code)
}

// Link is the same address in the usual lower case, for printing as text
// beside the code and for spreadsheets.
func Link(base, code string) string {
	return strings.TrimRight(base, "/") + "/rsvp/" + code
}

const quiet = 4 // modules of white border scanners need around the code

// SVG draws text as a QR code: black on white, sized by the page it's placed
// in, sharp at any print size.
func SVG(text string) (string, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	n := c.Size + 2*quiet
	var path strings.Builder
	for y := range c.Size {
		for x := 0; x < c.Size; x++ {
			if !c.Black(x, y) {
				continue
			}
			run := 1
			for c.Black(x+run, y) {
				run++
			}
			fmt.Fprintf(&path, "M%d %dh%dv1h-%dz", x+quiet, y+quiet, run, run)
			x += run - 1
		}
	}
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`+
		`<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="%s"/></svg>`+"\n", n, n, n, n, path.String()), nil
}

// PNG draws text as a QR code at 24 pixels per module (about 800 px square),
// for tools that won't take SVG.
func PNG(text string) ([]byte, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	c.Scale = 24
	return c.PNG(), nil
}

// Size is the code's width in modules, without the border.
func Size(text string) (int, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return 0, err
	}
	return c.Size, nil
}
