package resources

import "testing"

func TestTemplatesCompile(t *testing.T) {
	if err := ValidateTemplates(); err != nil {
		t.Fatal(err)
	}
}
