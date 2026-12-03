// Command evmat manages a multi-source evidence matrix with a local mock
// source, JSON-backed audit records and an HTTP matrix page.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"time"

	"evmat/internal/evidence"
	"evmat/internal/service"
	"evmat/internal/web"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "evmat:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	fs := flag.NewFlagSet("evmat", flag.ExitOnError)
	dataDir := fs.String("data", "data", "directory holding evidence.json, audit.json and matrix.json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, err := service.New(*dataDir)
	if err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) == 0 {
		usage()
		return nil
	}
	command := rest[0]
	rest = rest[1:]

	switch command {
	case "ingest":
		return cmdIngest(svc, rest)
	case "add":
		return cmdAdd(svc, rest)
	case "confidence":
		return cmdConfidence(svc, rest)
	case "scope":
		return cmdScope(svc, rest)
	case "lock":
		return cmdLock(svc, rest, true)
	case "unlock":
		return cmdLock(svc, rest, false)
	case "matrix":
		return printJSON(svc.Matrix)
	case "audit":
		return printJSON(svc.Store.Audit())
	case "serve":
		return cmdServe(svc, rest)
	case "help":
		usage()
		return nil
	default:
		return fmt.Errorf("unknown command %q", command)
	}
}

func cmdIngest(svc *service.Service, args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ExitOnError)
	conclusion := fs.String("conclusion", "", "conclusion the evidence belongs to")
	stance := fs.String("stance", "support", "support, against or unknown")
	if err := fs.Parse(args); err != nil {
		return err
	}
	result, err := svc.IngestMock(*conclusion, evidence.Stance(*stance))
	if err != nil {
		return err
	}
	return printJSON(result)
}

func cmdAdd(svc *service.Service, args []string) error {
	fs := flag.NewFlagSet("add", flag.ExitOnError)
	in := &evidence.AddInput{}
	expires := fs.String("expires-in", "", "TTL such as 24h; evidence moves to the expired group afterwards")
	fs.StringVar(&in.Conclusion, "conclusion", "", "conclusion")
	fs.StringVar((*string)(&in.Stance), "stance", "support", "support, against or unknown")
	fs.StringVar(&in.Source, "source", "", "source identifier")
	fs.StringVar(&in.Title, "title", "", "evidence title")
	fs.StringVar(&in.Content, "content", "", "evidence content")
	fs.StringVar(&in.Supersedes, "supersedes", "", "ID of the version this one replaces")
	fs.StringVar((*string)(&in.Confidence), "confidence", "medium", "high, medium or low")
	fs.StringVar(&in.Scope, "scope", "", "applicability range")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *expires != "" {
		d, err := time.ParseDuration(*expires)
		if err != nil {
			return err
		}
		t := time.Now().Add(d)
		in.ExpiresAt = &t
	}
	created, err := svc.Store.Add(*in)
	if err != nil {
		return err
	}
	evidence.RefreshCell(svc.Matrix, svc.Store.All(), time.Now(), nil, created.ID)
	if err := svc.WriteMatrixCache(); err != nil {
		return err
	}
	return printJSON(created)
}

func cmdConfidence(svc *service.Service, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: evmat confidence <id> <high|medium|low>")
	}
	result, err := svc.MarkConfidence(args[0], evidence.Confidence(args[1]))
	if err != nil {
		return err
	}
	return printJSON(result)
}

func cmdScope(svc *service.Service, args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: evmat scope <id> <applicability range>")
	}
	result, err := svc.MarkScope(args[0], args[1])
	if err != nil {
		return err
	}
	return printJSON(result)
}

func cmdLock(svc *service.Service, args []string, locked bool) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: evmat lock|unlock <id>")
	}
	result, err := svc.SetLocked(args[0], locked)
	if err != nil {
		return err
	}
	return printJSON(result)
}

func cmdServe(svc *service.Service, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	handler, err := web.NewHandler(svc)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	handler.Routes(mux)
	fmt.Printf("matrix page: http://localhost%s/matrix\n", *addr)
	return http.ListenAndServe(*addr, mux)
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func usage() {
	fmt.Print(`evmat - multi-source evidence matrix

commands:
  ingest   -conclusion C -stance support|against|unknown   fetch one local mock item
  add      -conclusion C -stance ... -source ... -title ... add evidence (optional -supersedes, -expires-in)
  confidence <id> high|medium|low                            mark credibility
  scope <id> "applicability range"                           mark applicability
  lock <id> / unlock <id>                                     lock/unlock key evidence
  matrix                                                      print the matrix JSON
  audit                                                       print the audit JSON
  serve -addr :8080                                           serve the matrix page and API

all commands accept -data to choose the JSON storage directory.
`)
}
