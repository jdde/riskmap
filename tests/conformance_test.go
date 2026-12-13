package tests

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/jdde/riskmap/internal/config"
	"github.com/jdde/riskmap/internal/eval"
	"github.com/jdde/riskmap/internal/result"
)

// conformanceCase mirrors one case in conformance/cases/*.yml. The format and
// the comparison rule are described in conformance/README.md.
type conformanceCase struct {
	Name        string            `yaml:"name"`
	Files       map[string]string `yaml:"files"`
	Paths       []string          `yaml:"paths"`
	PathsBase64 []string          `yaml:"paths_base64"`
	Incomplete  bool              `yaml:"incomplete"`
	Expect      any               `yaml:"expect"`
}

func TestConformance(t *testing.T) {
	files, err := filepath.Glob("../conformance/cases/*.yml")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 7 {
		t.Fatalf("found %d case files, want at least 7", len(files))
	}
	total := 0
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var cases []conformanceCase
		if err := yaml.Unmarshal(data, &cases); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		names := map[string]bool{}
		for _, c := range cases {
			if c.Name == "" || names[c.Name] || c.Expect == nil {
				t.Fatalf("%s: a case needs a unique name and an expectation: %q", file, c.Name)
			}
			names[c.Name] = true
			total++
			t.Run(strings.TrimSuffix(filepath.Base(file), ".yml")+"/"+c.Name, func(t *testing.T) {
				runConformanceCase(t, c)
			})
		}
	}
	t.Logf("%d conformance cases", total)
}

func runConformanceCase(t *testing.T, c conformanceCase) {
	paths := make([][]byte, 0, len(c.Paths)+len(c.PathsBase64))
	for _, p := range c.Paths {
		paths = append(paths, []byte(p))
	}
	for _, p := range c.PathsBase64 {
		decoded, err := base64.StdEncoding.DecodeString(p)
		if err != nil {
			t.Fatalf("paths_base64: %v", err)
		}
		paths = append(paths, decoded)
	}

	output := conformanceOutput(c.Files, paths, !c.Incomplete)
	var actual any
	if err := json.Unmarshal(output, &actual); err != nil {
		t.Fatalf("the output is not JSON: %v\n%s", err, output)
	}
	// YAML and JSON decode numbers into different Go types. A round trip
	// through JSON gives the expectation the same types as the output.
	expect, err := json.Marshal(c.Expect)
	if err != nil {
		t.Fatal(err)
	}
	var expected any
	if err := json.Unmarshal(expect, &expected); err != nil {
		t.Fatal(err)
	}
	if err := conforms(expected, actual, ""); err != nil {
		t.Errorf("%v\noutput:\n%s", err, output)
	}

	// The order of the paths must not change a single byte.
	reversed := make([][]byte, len(paths))
	for i, p := range paths {
		reversed[len(paths)-1-i] = p
	}
	if again := conformanceOutput(c.Files, reversed, !c.Incomplete); !bytes.Equal(again, output) {
		t.Errorf("the paths in reverse order give other output:\n%s", again)
	}
}

// conformanceOutput runs the evaluation as a tool would: rule files in, JSON
// result out.
func conformanceOutput(files map[string]string, paths [][]byte, complete bool) []byte {
	if _, present := files[config.FileName]; !present {
		return result.NoConfig(nil)
	}
	contents := map[string][]byte{}
	for name, content := range files {
		contents[name] = []byte(content)
	}
	policy := result.NewPolicy("", contents)
	cfg, err := config.Load(contents)
	if err != nil {
		var invalid *config.InvalidError
		errors.As(err, &invalid)
		return result.InvalidConfig(policy, invalid.Problems, nil)
	}
	return result.Classified(cfg, policy, eval.Evaluate(cfg, paths, complete), nil)
}

// conforms compares an expectation with the output, as conformance/README.md
// describes: an object only needs the keys it names, except that a "labels"
// object must have exactly the expected keys; a list must have the same
// length and its entries are compared one by one; anything else must be
// equal.
func conforms(expected, actual any, where string) error {
	switch e := expected.(type) {
	case map[string]any:
		a, isObject := actual.(map[string]any)
		if !isObject {
			return fmt.Errorf("%s: want an object, got %v", show(where), actual)
		}
		if strings.HasSuffix(where, "labels") {
			if extra := extraKeys(e, a); len(extra) > 0 {
				return fmt.Errorf("%s: unexpected dimensions %v, got %v", show(where), extra, a)
			}
		}
		for _, key := range sortedKeys(e) {
			value, present := a[key]
			if !present {
				return fmt.Errorf("%s: %q is missing", show(where), key)
			}
			if err := conforms(e[key], value, where+"."+key); err != nil {
				return err
			}
		}
		return nil
	case []any:
		a, isList := actual.([]any)
		if !isList || len(a) != len(e) {
			return fmt.Errorf("%s: want %d entries, got %v", show(where), len(e), actual)
		}
		for i := range e {
			if err := conforms(e[i], a[i], fmt.Sprintf("%s[%d]", where, i)); err != nil {
				return err
			}
		}
		return nil
	default:
		if !reflect.DeepEqual(expected, actual) {
			return fmt.Errorf("%s: want %#v, got %#v", show(where), expected, actual)
		}
		return nil
	}
}

func show(where string) string {
	if where == "" {
		return "result"
	}
	return "result" + where
}

func extraKeys(expected, actual map[string]any) []string {
	var extra []string
	for key := range actual {
		if _, named := expected[key]; !named {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	return extra
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// The comparison itself must catch mistakes, or the cases prove nothing.
func TestConforms(t *testing.T) {
	actual := map[string]any{
		"status": "ok",
		"labels": map[string]any{"risk": "low", "owned": false},
		"paths":  []any{map[string]any{"path": "a"}, map[string]any{"path": "b"}},
	}
	cases := []struct {
		expected any
		fails    bool
	}{
		{map[string]any{"status": "ok"}, false},
		{map[string]any{"status": "incomplete"}, true},
		{map[string]any{"errors": []any{}}, true},
		{map[string]any{"labels": map[string]any{"risk": "low", "owned": false}}, false},
		{map[string]any{"labels": map[string]any{"risk": "low"}}, true},
		{map[string]any{"paths": []any{map[string]any{"path": "a"}}}, true},
		{map[string]any{"paths": []any{map[string]any{"path": "b"}, map[string]any{"path": "a"}}}, true},
		{map[string]any{"paths": []any{map[string]any{}, map[string]any{"path": "b"}}}, false},
		{map[string]any{"status": map[string]any{}}, true},
	}
	for i, c := range cases {
		if err := conforms(c.expected, actual, ""); (err != nil) != c.fails {
			t.Errorf("case %d: error %v, want an error: %v", i, err, c.fails)
		}
	}
}
