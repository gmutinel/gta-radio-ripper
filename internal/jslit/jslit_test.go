package jslit

import (
	"reflect"
	"testing"
)

func TestParseValueStringsAndFlags(t *testing.T) {
	src := `{id:"a",'q':'it\'s',tpl:` + "`say \"hi\" it's`" + `,u:"\u00e8\u{1F600}\uD83D\uDE00",n:-1.5e2,h:0x1F,b:!0,f:!1,z:void 0,arr:[1,"x",],}`
	v, end, err := ParseValue(src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if end != len(src) {
		t.Fatalf("end=%d want %d", end, len(src))
	}
	o := v.(*Object)
	want := map[string]any{
		"id": "a", "q": "it's", "tpl": `say "hi" it's`, "u": "è😀😀",
		"n": -150.0, "h": 31.0, "b": true, "f": false, "z": nil,
		"arr": []any{1.0, "x"},
	}
	for k, w := range want {
		if got := o.Values[k]; !reflect.DeepEqual(got, w) {
			t.Errorf("%s = %#v, want %#v", k, got, w)
		}
	}
	if !reflect.DeepEqual(o.Keys, []string{"id", "q", "tpl", "u", "n", "h", "b", "f", "z", "arr"}) {
		t.Errorf("key order lost: %v", o.Keys)
	}
}

func TestTemplateInterpolationRejected(t *testing.T) {
	if _, _, err := ParseValue("`a${b}`", 0); err == nil {
		t.Fatal("expected error for interpolation")
	}
}

func TestParseModuleNamedExports(t *testing.T) {
	src := `const t={source:"x",tracks:[{t:0,title:'A'}]},e={source:"y",tracks:[]};export{t as LTnXhpncxuA,e as "-K21D_NgW7E",t};`
	m, err := ParseModule(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"LTnXhpncxuA", "-K21D_NgW7E", "t"} {
		if _, ok := m.Exports[k].(*Object); !ok {
			t.Errorf("export %q not resolved: %#v", k, m.Exports[k])
		}
	}
	tr := m.Exports["LTnXhpncxuA"].(*Object).Values["tracks"].([]any)[0].(*Object)
	if tr.Values["title"] != "A" {
		t.Errorf("title = %v", tr.Values["title"])
	}
}

func TestParseModuleDefaultWithRefs(t *testing.T) {
	src := "const a={t:1};\nexport default {X:a,Y:{t:2}};"
	m, err := ParseModule(src)
	if err != nil {
		t.Fatal(err)
	}
	d := m.Default.(*Object)
	if d.Values["X"].(*Object).Values["t"] != 1.0 {
		t.Fatalf("ref not resolved: %#v", d.Values["X"])
	}
}
