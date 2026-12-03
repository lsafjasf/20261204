package main

import (
	"flag"
	"log"
	"net/http"

	"faultrecovery/internal/recovery"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	archivePath := flag.String("archive", "data/records.json", "JSON archive file")
	flag.Parse()

	store, err := recovery.OpenStore(*archivePath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	svc := recovery.NewService(store)
	handler := recovery.NewHandler(svc)

	mux := http.NewServeMux()
	handler.Routes(mux)
	mux.Handle("/", http.FileServer(http.Dir("static")))

	log.Printf("fault recovery page: http://localhost%s", *addr)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
