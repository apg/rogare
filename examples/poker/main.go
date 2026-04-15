package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
)

func main() {
	port := "8080"
	if p := os.Getenv("PORT"); p != "" {
		port = p
	}

	srv := NewServer()

	fmt.Printf("Poker server listening on :%s\n", port)
	fmt.Println()
	fmt.Println("Endpoints:")
	fmt.Println("  POST /games              — start a new game")
	fmt.Println("  GET  /games/{id}         — view your hand")
	fmt.Println("  POST /games/{id}/redeal  — discard and redraw")
	fmt.Println("  POST /games/{id}/score   — score against opponents")
	fmt.Println()
	fmt.Println("Example:")
	fmt.Printf("  curl -X POST localhost:%s/games -d '{\"opponents\":4}'\n", port)

	log.Fatal(http.ListenAndServe(":"+port, srv.Routes()))
}
