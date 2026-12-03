package main

import (
	"directfin/internal/buildinfo"
	"directfin/internal/server"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("Directfin " + buildinfo.Version)
		return
	}
	server.Main()
}
