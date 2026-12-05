package main

import (
	"encoding/json"
	"fmt"
	"github.com/tommac/contextless/internal/config"
	"github.com/tommac/contextless/internal/engine"
	"github.com/tommac/contextless/internal/store"
	"github.com/tommac/contextless/internal/vault"
	"os"
)

type Trial struct {
	ID, Question, Previous, Update string
	Historical                     bool
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func route(cfg config.Config, t Trial) bool {
	e, err := engine.Create(cfg, t.ID, "Reader study", "controlled update")
	check(err)
	defer e.Close()
	before, err := e.V.AppendTurn(vault.RoleUser, "source", "", "", t.Previous)
	check(err)
	check(e.Reindex())
	end := 0
	if t.Historical {
		end = before.Seq
	}
	evidence := store.ReceiptEvidence{Turn: before.ID, BodySHA: before.BodySHA, Start: 0, End: len(before.Body), Seg: vault.AtomSeg, Quote: t.Previous}
	receipt, err := e.CreateReceipt(t.Question, "", t.Previous, end, []store.ReceiptEvidence{evidence}, nil, "", "")
	check(err)
	after, err := e.V.AppendTurn(vault.RoleUser, "source", "", "", t.Update)
	check(err)
	alerts, err := e.CheckStaleReceipts(after, nil, nil)
	check(err)
	for _, a := range alerts {
		if a.ReceiptID == receipt.ID {
			return true
		}
	}
	return false
}
func main() {
	var trials []Trial
	check(json.NewDecoder(os.Stdin).Decode(&trials))
	dir, err := os.MkdirTemp("", "contextless-reader-routes-")
	check(err)
	defer os.RemoveAll(dir)
	cfg := config.Default()
	cfg.Root = dir
	cfg.Sandbox = false
	out := map[string]bool{}
	for _, t := range trials {
		out[t.ID] = route(cfg, t)
	}
	bytes, err := json.Marshal(out)
	check(err)
	fmt.Println(string(bytes))
}
