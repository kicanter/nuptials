package content

import (
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/yuin/goldmark"
)

// FAQ is one question with its answer rendered from Markdown.
type FAQ struct {
	Question string
	Answer   string // HTML from goldmark (raw HTML in the source is not passed through)
}

//go:embed faq/*.md
var faqFiles embed.FS

// LoadFAQ reads the embedded faq/*.md in filename order. The first line of
// each file must be "# <question>"; the rest is the Markdown answer.
func LoadFAQ() ([]FAQ, error) {
	names, err := fs.Glob(faqFiles, "faq/*.md")
	if err != nil {
		return nil, err
	}
	faqs := make([]FAQ, 0, len(names))
	for _, name := range names { // fs.Glob returns sorted names
		src, err := fs.ReadFile(faqFiles, name)
		if err != nil {
			return nil, err
		}
		heading, body, _ := strings.Cut(string(src), "\n")
		question, ok := strings.CutPrefix(heading, "# ")
		if !ok {
			return nil, fmt.Errorf("%s: first line must be \"# <question>\"", path.Base(name))
		}
		var answer bytes.Buffer
		if err := goldmark.Convert([]byte(body), &answer); err != nil {
			return nil, fmt.Errorf("%s: %w", path.Base(name), err)
		}
		faqs = append(faqs, FAQ{Question: strings.TrimSpace(question), Answer: answer.String()})
	}
	return faqs, nil
}
