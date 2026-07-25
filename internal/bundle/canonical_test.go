package bundle

import "testing"

func TestCanonicalizeOctopusJSON(t *testing.T) {
	input := []byte(`{"z":null,"b":2,"a":{"drop":null,"text":"<tag>","array":[3,null,{"y":null,"x":1}]}}`)
	got, err := Canonicalize(input)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"a":{"array":[3,null,{"x":1}],"text":"<tag>"},"b":2}`
	if string(got) != want {
		t.Fatalf("canonical JSON mismatch\n got: %s\nwant: %s", got, want)
	}
}
