// Command documentbench joins private, offline review envelopes. No publication path.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

type check struct {
	ID     string
	Status string
	Pages  []int
	Reason string
}

type part struct {
	Revision, Scope, Finish string
	Checks                  []check
}

type trial struct {
	Revision string
	Pages    int
	Split    bool
	Parts    []part
}

var invalid = errors.New("incomplete or inconsistent review")

// Scope and revision come from the frozen request manifest, never the model.
// IDs are qualified by question block even for the monolithic control.
func join(t trial) (map[string]check, error) {
	if t.Revision == "" || t.Pages < 1 {
		return nil, invalid
	}
	wanted := map[string]bool{"AB": true}
	if t.Split {
		wanted = map[string]bool{"A": true, "B": true}
	}
	result := make(map[string]check)
	for _, p := range t.Parts {
		if p.Revision != t.Revision || !wanted[p.Scope] || p.Finish != "STOP" {
			return nil, invalid
		}
		delete(wanted, p.Scope)
		for _, c := range p.Checks {
			if len(c.ID) != 2 || !strings.Contains(p.Scope, c.ID[:1]) || c.ID[1] < '1' || c.ID[1] > '3' ||
				len(c.Pages) == 0 || strings.TrimSpace(c.Reason) == "" {
				return nil, invalid
			}
			if _, exists := result[c.ID]; exists {
				return nil, invalid
			}
			for _, n := range c.Pages {
				if n < 1 || n > t.Pages {
					return nil, invalid
				}
			}
			switch c.Status {
			case "OK", "ERREUR", "OMISSION", "INCERTAIN":
			default:
				return nil, invalid
			}
			result[c.ID] = c
		}
	}
	if len(wanted) != 0 || len(result) != 6 {
		return nil, invalid
	}
	return result, nil
}

func main() {
	var t trial
	in := json.NewDecoder(os.Stdin)
	in.DisallowUnknownFields()
	if in.Decode(&t) != nil || in.Decode(new(any)) != io.EOF {
		fmt.Fprintln(os.Stderr, invalid)
		os.Exit(1)
	}
	checks, err := join(t)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err = json.NewEncoder(os.Stdout).Encode(checks); err != nil {
		panic(err)
	}
}
