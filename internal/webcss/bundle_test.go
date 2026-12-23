package webcss

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestBundleQueryAndWhitespace(t *testing.T) {
	files := fstest.MapFS{
		"styles.css": {Data: []byte(`@import url("sub/x.css?v=1");`)},
		"sub/x.css":  {Data: []byte(`.x{background:url(" /logo.svg")} .y{background:url(?v=1)}`)},
	}
	css, _, err := Bundle(files)
	if err != nil || !strings.Contains(string(css), `url("/logo.svg")`) || !strings.Contains(string(css), `url(./sub/x.css?v=1)`) {
		t.Fatal(err, string(css))
	}
}
