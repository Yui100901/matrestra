package search

import (
	"github.com/Yui100901/matrestra/api"
	"strings"
	"testing"
)

func TestCompactVisibleNamesKeepIdentifiersExact(t *testing.T) {
	for _, term := range []string{"灯具101室", "灯具 101 室", "灯具 室"} {
		c := Collector{keyword: term, terms: strings.Fields(term), seen: map[key]struct{}{}, size: 10}
		c.Add(api.ResourceHit{Kind: "node", ID: "one", Name: "灯 具 101 室"})
		c.Add(api.ResourceHit{Kind: "node", ID: "two", Name: "南楼灯具101室"})
		if len(c.top) != 2 {
			t.Fatal(term, c.top)
		}
		if term != "灯具 室" && c.top[0].rank != 1 && c.top[1].rank != 1 {
			t.Fatal("exact name lost", c.top)
		}
	}
	c := Collector{keyword: "101102", terms: []string{"101102"}, seen: map[key]struct{}{}, size: 10}
	c.Add(api.ResourceHit{Kind: "node", ID: "101", ParentID: "102", Name: "south facade"})
	if len(c.top) != 0 || compactName("south facade") != "south facade" {
		t.Fatal("collapsed unrelated terms")
	}
}
