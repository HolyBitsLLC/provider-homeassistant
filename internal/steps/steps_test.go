package steps

import (
	"strings"
	"testing"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
)

func raw(s string) apiextensionsv1.JSON { return apiextensionsv1.JSON{Raw: []byte(s)} }

func TestDecode(t *testing.T) {
	out, err := Decode(map[string]apiextensionsv1.JSON{
		"user":    raw(`{"host":"10.0.0.5","port":8123,"nested":{"a":true}}`),
		"confirm": raw(`{}`),
		"empty":   raw(`null`),
		"nil":     {},
	})
	if err != nil {
		t.Fatalf("Decode() error: %v", err)
	}
	if out["user"]["host"] != "10.0.0.5" || out["user"]["port"] != float64(8123) {
		t.Errorf("user = %v", out["user"])
	}
	if len(out["confirm"]) != 0 || len(out["empty"]) != 0 || len(out["nil"]) != 0 {
		t.Errorf("empty steps = %v", out)
	}

	_, err = Decode(map[string]apiextensionsv1.JSON{"user": raw(`"a-string-secret-value"`)})
	if err == nil {
		t.Fatal("Decode(non-object) error = nil")
	}
	if !strings.Contains(err.Error(), `steps["user"]`) {
		t.Errorf("error = %v, want step id", err)
	}
	if strings.Contains(err.Error(), "a-string-secret-value") {
		t.Errorf("error leaked raw step value: %v", err)
	}
}

func TestDecodeSensitiveNeverLeaks(t *testing.T) {
	out, err := DecodeSensitive([]byte(`{"user":{"password":"p@ss","confirm":null}}`))
	if err != nil {
		t.Fatalf("DecodeSensitive() error: %v", err)
	}
	if out["user"]["password"] != "p@ss" || len(out["confirm"]) != 0 {
		t.Errorf("out = %v", out)
	}

	for _, payload := range []string{`not-json p@ss-secret`, `{"user":"p@ss-secret"}`, `{"user": [1,2]}`} {
		_, err := DecodeSensitive([]byte(payload))
		if err == nil {
			t.Fatalf("DecodeSensitive(%q) error = nil", payload)
		}
		if strings.Contains(err.Error(), "p@ss-secret") {
			t.Errorf("error leaked secret: %v", err)
		}
	}
}

func TestMergeSensitiveWinsAndDoesNotMutateBase(t *testing.T) {
	base := map[string]map[string]any{
		"user": {"host": "old", "port": 8123, "nested": map[string]any{"a": 1, "b": 2}},
	}
	sensitive := map[string]map[string]any{
		"user":  {"password": "secret", "nested": map[string]any{"b": 3}},
		"extra": {"token": "tok"},
	}
	merged := Merge(base, sensitive)
	if merged["user"]["host"] != "old" || merged["user"]["password"] != "secret" {
		t.Errorf("merged user = %v", merged["user"])
	}
	nested := merged["user"]["nested"].(map[string]any)
	if nested["a"] != 1 || nested["b"] != 3 {
		t.Errorf("merged nested = %v", nested)
	}
	if merged["extra"]["token"] != "tok" {
		t.Errorf("merged extra = %v", merged["extra"])
	}
	if _, ok := base["user"]["password"]; ok {
		t.Errorf("base was mutated: %v", base)
	}
	if _, ok := base["extra"]; ok {
		t.Errorf("base was mutated with extra step: %v", base)
	}
}

func TestHashAndDigest(t *testing.T) {
	a := map[string]apiextensionsv1.JSON{"user": raw(`{"host":"x","port":1}`)}
	b := map[string]apiextensionsv1.JSON{"user": raw(`{ "port": 1, "host": "x" }`)}
	c := map[string]apiextensionsv1.JSON{"user": raw(`{"host":"y","port":1}`)}
	if Hash(a) != Hash(b) {
		t.Errorf("Hash differs for semantically equal steps: %s vs %s", Hash(a), Hash(b))
	}
	if Hash(a) == Hash(c) {
		t.Errorf("Hash equal for different steps")
	}
	if !strings.HasPrefix(Hash(a), "sha256:") {
		t.Errorf("Hash = %q", Hash(a))
	}
	d1 := Digest(a, "ns/secret/key@1")
	d2 := Digest(a, "ns/secret/key@2")
	if d1 == d2 {
		t.Errorf("Digest did not change with descriptor")
	}
	if Digest(a, "") == Digest(c, "") {
		t.Errorf("Digest equal for different steps")
	}
}
