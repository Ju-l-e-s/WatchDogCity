package main

import (
	"fmt"
	"maps"
	"testing"
)

func control() trial {
	t := trial{"revision", 3, true, nil}
	for _, scope := range []string{"B", "A"} {
		p := part{Scope: scope}
		p.Revision, p.Finish = t.Revision, "STOP"
		for i := 1; i <= 3; i++ {
			p.Checks = append(p.Checks, check{fmt.Sprint(scope, i), "OK", []int{2}, "preuve"})
		}
		t.Parts = append(t.Parts, p)
	}
	return t
}

func TestJoin(t *testing.T) {
	c := control()
	c.Parts[0].Checks[2].Status = "OMISSION"
	combined := part{c.Revision, "AB", "STOP", append(c.Parts[1].Checks, c.Parts[0].Checks...)}
	for _, x := range []trial{c, {c.Revision, 3, false, []part{combined}}} {
		if r, err := join(x); err != nil || r["B3"].Status != "OMISSION" {
			t.Fatal("lost finding")
		}
	}
	for _, change := range []func(*trial){
		func(x *trial) { x.Parts = x.Parts[:1] },
		func(x *trial) { x.Parts[0] = x.Parts[1] },
		func(x *trial) { x.Revision = "correction" },
		func(x *trial) { x.Parts[1].Finish = "MAX_TOKENS" },
		func(x *trial) { x.Parts[1].Checks = x.Parts[1].Checks[:2] },
		func(x *trial) { x.Parts[1].Checks[0].ID = "A2" },
		func(x *trial) { x.Parts[0].Checks[0].Pages = []int{999} },
		func(x *trial) { x.Parts[1].Checks[0].Status = "" },
		func(x *trial) { x.Parts[0].Checks, x.Parts[1].Checks = x.Parts[1].Checks, x.Parts[0].Checks },
	} {
		x := control()
		change(&x)
		if _, err := join(x); err == nil {
			t.Fatal("accepted invalid assembly")
		}
	}
}

// Synthetic reference after independent annotation. A paraphrase has the
// same semantic tuple but must carry a fresh proof of its own wording.
type link struct{ Operation, Role, Value string }
type inventory map[string]link

func matches(ref, got inventory, content, reviewed string) bool {
	return content != "" && content == reviewed && maps.Equal(ref, got)
}

func TestRelations(t *testing.T) {
	ref := inventory{
		"signature": {"grant", "condition", "signature"},
		"deadline":  {"grant", "date", "unknown-secondary"},
		"stage":     {"grant", "stage", "awarded"},
		"mode":      {"service", "mode", "two payments"},
		"term":      {"service", "date", "six months"},
		"balance":   {"service", "condition", "invoice and report"},
		"subsidy":   {"request", "stage", "requested"},
		"recipient": {"grant", "recipient", "association"},
		"amount":    {"grant", "ceiling", "+100"},
	}
	for _, text := range []string{"attribution", "aide accordée"} {
		if !matches(ref, maps.Clone(ref), text, text) {
			t.Fatal(text)
		}
	}
	if matches(ref, ref, "correction", "attribution") {
		t.Fatal("stale proof")
	}
	for key, l := range ref {
		x := maps.Clone(ref)
		delete(x, key)
		if matches(ref, x, "a", "a") {
			t.Fatal(key)
		}
		for _, wrong := range []link{ref["signature"], ref["mode"], {"request", l.Role, l.Value}, {l.Operation, l.Role, "paid"}, {l.Operation, l.Role, "exempt"}, {l.Operation, l.Role, "-100"}} {
			if wrong == l {
				continue
			}
			x[key] = wrong
			if matches(ref, x, "a", "a") {
				t.Fatal(key, wrong)
			}
		}
	}
	for a := range 8 {
		for b := range 5 {
			public := inventory{"A": {"group1", "date", fmt.Sprint(a)}, "B": {"group2", "date", fmt.Sprint(b + 8)}}
			x := maps.Clone(public)
			x["A"], x["B"] = link{"group1", "date", public["B"].Value}, link{"group2", "date", public["A"].Value}
			if matches(public, x, "a", "a") {
				t.Fatal("calendar swap")
			}
		}
	}
}
