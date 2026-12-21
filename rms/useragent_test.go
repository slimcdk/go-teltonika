package rms

import (
	"bufio"
	"os"
	"runtime/debug"
	"strings"
	"testing"
)

func TestUserAgentNamesTheModulesVersion(t *testing.T) {
	const site = " (+https://github.com/slimcdk/go-teltonika)"
	for _, tc := range []struct {
		name string
		bi   *debug.BuildInfo
		want string
	}{
		{"no build information", nil, "go-teltonika/devel" + site},
		{
			"a program that uses the module",
			&debug.BuildInfo{
				Main: debug.Module{Path: "example.com/app", Version: "(devel)"},
				Deps: []*debug.Module{{Path: "github.com/slimcdk/go-teltonika", Version: "v0.1.0"}},
			},
			"go-teltonika/v0.1.0" + site,
		},
		{
			"the module's own command, installed at a version",
			&debug.BuildInfo{Main: debug.Module{Path: "github.com/slimcdk/go-teltonika", Version: "v0.1.0"}},
			"go-teltonika/v0.1.0" + site,
		},
		{
			"a build from a checkout",
			&debug.BuildInfo{Main: debug.Module{Path: "github.com/slimcdk/go-teltonika", Version: "(devel)"}},
			"go-teltonika/devel" + site,
		},
	} {
		if got := userAgent(tc.bi); got != tc.want {
			t.Errorf("%s: userAgent = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The version lookup finds the module by its path, so the path must be the one go.mod
// declares.
func TestModulePathIsTheModules(t *testing.T) {
	f, err := os.Open("../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if path, ok := strings.CutPrefix(sc.Text(), "module "); ok {
			if path != modulePath {
				t.Errorf("modulePath = %q, go.mod declares %q", modulePath, path)
			}
			return
		}
	}
	t.Fatal("go.mod declares no module")
}
