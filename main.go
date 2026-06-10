// Command fde-knowledge-engine is a single binary that is both an MCP stdio server
// (`serve`) and a CLI for researching prospect SMBs and accumulating a
// cross-company FDE knowledge base. See DESIGN.md for the full design.
package main

import "github.com/shion1305/fde-knowledge-engine/internal/cmd"

func main() {
	cmd.Execute()
}
