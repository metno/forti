package main

import (
	"flag"
	"log"
	"net/http"

	_ "github.com/metno/forti/internal/pollingdns" // registers the pollingdns:/// resolver scheme
	"github.com/metno/forti/xmlfrontend/internal/server"
	"github.com/metno/forti/xmlfrontend/internal/server/config"
)

func main() {
	upstream := flag.String("upstream", "localhost:5051", "get data from the given grpc server. Use pollingdns:///host:port to keep re-resolving DNS at a fixed interval while the upstream is not yet resolvable")
	configFile := flag.String("config", "xmlformat.json", "read json formatting instructions from the given file")
	flag.Parse()

	if err := config.Initialize(*configFile); err != nil {
		log.Fatalf("unable to read configuration: %s", err)
	}

	server, err := server.New(*upstream)
	if err != nil {
		log.Fatalln(err)
	}

	http.Handle("/", server)

	log.Println("ready")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
