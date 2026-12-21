package catalog

import (
	"reflect"
	"testing"
)

const testBundle = `var x=1;const Os="https://audio.example.test",V=[{id:"g1",title:"Game One",short:"G1",year:1997,stations:[{id:"s-a",name:"Station A",yt:"AAAAAAAAAAA",duration:600},{id:"s-b",name:"B's \"FM\"",yt:"BBBBBBBBBBB",alt:!0,duration:900,skip:[[500,900]]},{id:"nope",name:"No Audio"}]},{id:"g2",title:"Game: Two & Co",short:"G2",year:2013,stations:[{id:"s-a",name:"Station A",yt:"AAAAAAAAAAA",duration:600}]}];function f(){return{id:"x",title:y}}`

const testTracklists = "const t={source:\"shazam\",tracks:[{t:0,title:'It\\'s — One'},{t:120,title:`Two \"Q\"`}]},e={source:\"chapters\",tracks:[{t:30,title:\"Art — Song\"},{t:400,title:\"Late\"},{t:600,title:\"In skip\"}]};export{t as AAAAAAAAAAA,e as BBBBBBBBBBB};"

func TestParse(t *testing.T) {
	c, err := Parse(testBundle, testTracklists)
	if err != nil {
		t.Fatal(err)
	}
	if c.AudioBase != "https://audio.example.test" {
		t.Errorf("audio base %q", c.AudioBase)
	}
	if len(c.Games) != 2 || c.Games[1].Title != "Game: Two & Co" {
		t.Fatalf("games: %+v", c.Games)
	}
	sts := c.Stations()
	if len(sts) != 3 {
		t.Fatalf("stations: %d (station without yt must be skipped)", len(sts))
	}
	b := sts[1]
	if !b.Alt || b.Name != `B's "FM"` || !reflect.DeepEqual(b.Skip, [][2]float64{{500, 900}}) || b.Source != "chapters" {
		t.Errorf("station b: %+v", b)
	}
	if sts[0].Tracks[0].Title != "It's — One" || sts[0].Tracks[1].Title != `Two "Q"` {
		t.Errorf("titles: %+v", sts[0].Tracks)
	}
	if got := c.AudioURL(sts[0]); got != "https://audio.example.test/stations/AAAAAAAAAAA.m4a" {
		t.Errorf("url %s", got)
	}
}

func TestSegmentsSkipAndIntro(t *testing.T) {
	c, err := Parse(testBundle, testTracklists)
	if err != nil {
		t.Fatal(err)
	}
	b := c.Stations()[1]
	segs, warns := b.Segments(SegmentOptions{Intro: true})
	if len(warns) != 1 {
		t.Errorf("warns: %v", warns)
	}
	want := []Segment{
		{Index: 0, Total: 2, Start: 0, End: 30, Title: "Intro", Name: "Intro"},
		{Index: 1, Total: 2, Start: 30, End: 400, Title: "Art — Song", Artist: "Art", Name: "Song"},
		{Index: 2, Total: 2, Start: 400, End: 500, Title: "Late", Name: "Late"},
	}
	if !reflect.DeepEqual(segs, want) {
		t.Errorf("segments:\n got %+v\nwant %+v", segs, want)
	}
	segs, _ = b.Segments(SegmentOptions{IgnoreSkip: true})
	if len(segs) != 3 || segs[2].End != -1 || segs[1].End != 600 {
		t.Errorf("ignore skip: %+v", segs)
	}
	a := c.Stations()[0]
	segs, _ = a.Segments(SegmentOptions{Intro: true})
	if len(segs) != 2 || segs[0].Index != 1 {
		t.Errorf("no intro expected when first track starts at 0: %+v", segs)
	}
}

func TestSortGamesByRelease(t *testing.T) {
	c := &Catalog{Games: []*Game{
		{ID: "vi", Year: 2026}, {ID: "new", Year: 2027}, {ID: "sa", Year: 2004},
		{ID: "advance", Year: 2004}, {ID: "london", Year: 1999}, {ID: "gta2", Year: 1999},
	}}
	c.sortGames()
	var got []string
	for _, g := range c.Games {
		got = append(got, g.ID)
	}
	want := []string{"london", "gta2", "sa", "advance", "vi", "new"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}
