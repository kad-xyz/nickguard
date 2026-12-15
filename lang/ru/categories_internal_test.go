package ru

import (
	"testing"
	"testing/fstest"
)

// The default column of categories.csv reads "on" or "off" in any case.
func TestReadCategoriesDefault(t *testing.T) {
	fsys := fstest.MapFS{"c.csv": {Data: []byte("name;group;default;description\n" +
		"a;g;on;A\nb;g;OFF;B\n")}}
	cats, err := readCategories(fsys, "c.csv")
	if err != nil {
		t.Fatal(err)
	}
	if len(cats) != 2 || cats[0].DefaultOff || !cats[1].DefaultOff {
		t.Errorf("readCategories = %+v, want a on and b off", cats)
	}
	fsys["c.csv"] = &fstest.MapFile{Data: []byte("name;group;default;description\na;g;true;A\n")}
	if _, err := readCategories(fsys, "c.csv"); err == nil {
		t.Error("readCategories with default \"true\": want an error")
	}
}
