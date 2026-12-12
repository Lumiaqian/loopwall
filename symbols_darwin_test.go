package main

import (
	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"testing"
)

func TestNativeSymbolCatalog(t *testing.T) {
	for _, name := range symbolNames {
		if _, ok := sfsymbols.Image(name, 32, s.RGB(0, 0, 0), sfsymbols.Options{}); !ok {
			t.Errorf("AppKit could not render %s", name)
		}
	}
}
