package main

import (
	"os"

	"github.com/import-shiburin/taloswitch/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
