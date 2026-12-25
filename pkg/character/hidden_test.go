package character

import (
	"os"
	"reflect"
	"testing"

	"github.com/hytale-tools/blockymodel-merger/pkg/registry"
)

func TestHiddenSlots(t *testing.T) {
	// Model paths resolve relative to the working directory, so run from
	// testdata. Models live in testdata/models: "assets/" is gitignored.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir("testdata"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	reg, err := registry.Load("", "data", "models")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		head, face string
		want       map[string]bool
	}{
		{"nothing worn", "", "", map[string]bool{}},
		{"simple hat hides nothing", "Bandana", "", map[string]bool{}},
		{"hood hides ears", "Hoodie.Red", "", map[string]bool{"ears": true, "earAccessory": true}},
		{"face accessory hides eyebrows", "", "Blindfold", map[string]bool{"eyebrows": true}},
		{"both combine", "Hoodie", "Blindfold", map[string]bool{"ears": true, "earAccessory": true, "eyebrows": true}},
		{"hidden face accessory hides nothing", "Bat_Mask", "Blindfold", map[string]bool{"ears": true, "earAccessory": true, "faceAccessory": true}},
		{"variant model counts", "", "Blindfold.Red.Thin", map[string]bool{"eyebrows": true}},
		{"missing model hides nothing", "Missing_Hood", "", map[string]bool{}},
		{"missing variant model hides nothing", "", "Blindfold.Red.Gone", map[string]bool{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &CharacterData{}
			if tt.head != "" {
				c.HeadAccessory = strptr(tt.head)
			}
			if tt.face != "" {
				c.FaceAccessory = strptr(tt.face)
			}
			if got := c.hiddenSlots(reg); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("hiddenSlots() = %v, want %v", got, tt.want)
			}
		})
	}
}
