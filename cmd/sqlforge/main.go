package main

import (
	"log"

	"github.com/ninofelino12/sqlbuilder/internal/server"
)

func main() {
	log.Fatal(server.Run())
}
