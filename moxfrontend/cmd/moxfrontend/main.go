package main

import (
	"flag"
	"log"
	"net/http"

	_ "github.com/metno/forti/internal/pollingdns" // registers the pollingdns:/// resolver scheme
	"github.com/metno/forti/moxfrontend/internal/server"
)

func main() {
	upstream := flag.String("upstream", "localhost:5052", "get data from the given grpc server. Use pollingdns:///host:port to keep re-resolving DNS at a fixed interval while the upstream is not yet resolvable")
	flag.Parse()

	server, err := server.New(*upstream)
	if err != nil {
		log.Fatalln(err)
	}

	http.Handle("/", server)

	log.Println("ready")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
