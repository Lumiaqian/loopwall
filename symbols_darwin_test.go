package main

import (
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/ui"
	"testing"
)

func TestNativeSymbolCatalog(t *testing.T) {
	for _, name := range symbolNames {
		if _, ok := sfsymbols.Image(name, 32, ui.RGB(0, 0, 0), sfsymbols.Options{}); !ok {
			t.Errorf("AppKit could not render %s", name)
		}
	}
}
