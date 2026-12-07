package db

import (
	"reflect"
	"testing"
)

func TestCharacterGroupsRoundTrip(t *testing.T) {
	d := openTestDB(t)

	got, err := d.GetCharacterGroups("u1")
	if err != nil || len(got) != 0 {
		t.Fatalf("empty user: %v %v", got, err)
	}
	saved, err := d.SetCharacterGroups("u1", []CharacterGroup{
		{ID: "a", Name: "  Main trio ", CharacterIDs: []int64{3, 1, 3, 2}},
		{ID: "b", Name: "", CharacterIDs: []int64{1}}, // no name: dropped
		{ID: "c", Name: "Empty", CharacterIDs: nil},   // no characters: dropped
		{ID: "a", Name: "Duplicate id", CharacterIDs: []int64{9}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []CharacterGroup{{ID: "a", Name: "Main trio", CharacterIDs: []int64{1, 2, 3}}}
	if !reflect.DeepEqual(saved, want) {
		t.Fatalf("saved = %+v, want %+v", saved, want)
	}
	got, _ = d.GetCharacterGroups("u1")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read back = %+v", got)
	}
	if other, _ := d.GetCharacterGroups("u2"); len(other) != 0 {
		t.Fatalf("groups leaked to another user: %+v", other)
	}
}
