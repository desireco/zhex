//go:build js

package lang

import (
	"errors"
	"io"
	"time"
)

func writePprof(_ io.Writer, _ time.Time, _ map[string]*pprofSample) error {
	return errors.New("pprof output is not available in js/wasm builds")
}
