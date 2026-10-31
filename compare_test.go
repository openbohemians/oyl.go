package oyl

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	sigsyaml "sigs.k8s.io/yaml"
	yamlv3 "sigs.k8s.io/yaml/goyaml.v3"
)

// Every file in testdata converts byte for byte as sigs.k8s.io/yaml converts
// it, or both fail. More YAML can be compared with OYL_COMPARE=dir.
func TestSameAsSigsYAML(t *testing.T) {
	dirs := []string{"testdata"}
	if d := os.Getenv("OYL_COMPARE"); d != "" {
		dirs = append(dirs, d)
	}
	n := 0
	for _, dir := range dirs {
		filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if ext := filepath.Ext(path); ext != ".yaml" && ext != ".yml" {
				return nil
			}
			in, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			n++
			compare(t, path, in, YAMLToJSON, sigsyaml.YAMLToJSON)
			compare(t, path+" (strict)", in, YAMLToJSONStrict, sigsyaml.YAMLToJSONStrict)
			return nil
		})
	}
	t.Logf("%d files", n)
	if n < 10 {
		t.Errorf("only %d files compared", n)
	}
}

func compare(t *testing.T, name string, in []byte, ours, theirs func([]byte) ([]byte, error)) {
	t.Helper()
	got, err1 := ours(in)
	want, err2 := theirs(in)
	switch {
	case err1 != nil && err2 != nil:
	case err1 != nil:
		t.Errorf("%s: oyl failed (%v), sigs.k8s.io/yaml gave %s", name, err1, want)
	case err2 != nil:
		t.Errorf("%s: sigs.k8s.io/yaml failed (%v), oyl gave %s", name, err2, got)
	case !bytes.Equal(got, want):
		t.Errorf("%s:\n oyl  %s\n sigs %s", name, got, want)
	}
}

// Helm's index types embed *chart.Metadata without a tag, which
// encoding/json, and so sigs.k8s.io/yaml, inlines.
type HelmMetadata struct {
	Name        string            `json:"name,omitempty"`
	Version     string            `json:"version,omitempty"`
	URL         string            `json:"url,omitempty"` // shadowed by HelmChartVersion's
	Annotations map[string]string `json:"annotations,omitempty"`
}

type HelmChartVersion struct {
	*HelmMetadata
	URLs   []string `json:"urls"`
	Digest string   `json:"digest,omitempty"`
	URL    string   `json:"url,omitempty"`
}

// Untagged, so the embedded struct's json tags decide.
type helmWrap struct {
	*HelmMetadata
}

// Keys claimed twice: a by two tagged fields at one depth (neither gets
// it), b by a tagged and an untagged one (the tagged), d by a shallower
// field (it).
type Claims1 struct {
	A string `json:"a"`
	B string `json:"b"`
	C string
	D string `json:"d"`
}

type Claims2 struct {
	A string `json:"a"`
	B string
	D string `json:"d"`
}

type Claims struct {
	Claims1
	*Claims2
	D string `json:"d"`
	E string `json:"e"`
}

type hidden struct {
	Z string `json:"z"`
}

type withHidden struct {
	hidden
	Q string `json:"q"`
}

type withHiddenPointer struct {
	*hidden
	Q string `json:"q"`
}

func TestEmbeddedAsSigsYAML(t *testing.T) {
	same := func(name, in string, oylOut, sigsOut any) {
		t.Helper()
		err1 := Unmarshal([]byte(in), oylOut, WithKnownFields())
		err2 := sigsyaml.UnmarshalStrict([]byte(in), sigsOut)
		if (err1 == nil) != (err2 == nil) {
			t.Errorf("%s: oyl %v, sigs.k8s.io/yaml %v", name, err1, err2)
		}
		if err1 == nil && !reflect.DeepEqual(oylOut, sigsOut) {
			t.Errorf("%s: oyl %+v, sigs.k8s.io/yaml %+v", name, oylOut, sigsOut)
		}
	}
	chart := "name: nginx\nversion: 25.2.13\nannotations: {category: Infrastructure}\nurls: [http://example.com/nginx.tgz]\ndigest: abc\nurl: old\n"
	same("chart version", chart, &HelmChartVersion{}, &HelmChartVersion{})
	same("no metadata", "urls: []\n", &HelmChartVersion{}, &HelmChartVersion{})
	same("unknown key", chart+"other: x\n", &HelmChartVersion{}, &HelmChartVersion{})
	same("untagged wrapper", "name: x\nversion: \"1\"\n", &helmWrap{}, &helmWrap{})
	same("claims", "b: one\nc: two\nd: three\ne: four\n", &Claims{}, &Claims{})
	same("a key neither gets", "a: one\n", &Claims{}, &Claims{})
	same("unexported embedded", "z: one\nq: two\n", &withHidden{}, &withHidden{})

	var c Claims
	if err := Unmarshal([]byte("b: one\nd: two\n"), &c); err != nil || c.Claims1.B != "one" || c.Claims2 != nil || c.D != "two" || c.Claims1.D != "" {
		t.Errorf("claims: %v %+v", err, c)
	}
	// encoding/json can't allocate a pointer to an unexported struct; oyl
	// leaves the field out.
	var h withHiddenPointer
	if err := Unmarshal([]byte("q: one\nz: two\n"), &h); err != nil || h.Q != "one" || h.hidden != nil {
		t.Errorf("unexported pointer: %v %+v", err, h)
	}

	out, err := Marshal(HelmChartVersion{HelmMetadata: &HelmMetadata{Name: "nginx", URL: "shadowed"}, URLs: []string{"u"}, URL: "old"})
	if err != nil || string(out) != "name: nginx\nurls:\n  - u\nurl: old\n" {
		t.Errorf("marshal: %v %q", err, out)
	}
	out, err = Marshal(HelmChartVersion{URLs: []string{"u"}})
	if err != nil || string(out) != "urls:\n  - u\n" {
		t.Errorf("marshal, no metadata: %v %q", err, out)
	}
}

// Where a struct has yaml tags, an untagged embedded struct is a key of
// its own, as in go-yaml.
type yamlBase struct {
	Name string `yaml:"name"`
}

type YAMLOuter struct {
	yamlBase
	Age int `yaml:"age"`
}

type YAMLBase struct {
	Name string `yaml:"name"`
}

type YAMLOuter2 struct {
	YAMLBase
	Age int `yaml:"age"`
}

func TestEmbeddedAsGoYAML(t *testing.T) {
	in := "yamlbase: {name: x}\nage: 3\n"
	var got, want YAMLOuter2
	if err := Unmarshal([]byte(in), &got, WithKnownFields()); err != nil {
		t.Fatal(err)
	}
	if err := yamlv3.Unmarshal([]byte(in), &want); err != nil {
		t.Fatal(err)
	}
	if got != want || got.Name != "x" {
		t.Errorf("oyl %+v, go-yaml %+v", got, want)
	}
	var u YAMLOuter // unexported and untagged: left out, as go-yaml does
	if err := Unmarshal([]byte("age: 3\n"), &u, WithKnownFields()); err != nil || u.Age != 3 {
		t.Errorf("unexported: %v %+v", err, u)
	}
}
