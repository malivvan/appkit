//go:build !android || cgo

// Command mcpgateway is a worked example of exposing appkit's Android native
// capability surface (accessibility control, notifications, secure storage,
// ...) as a Model Context Protocol (MCP) server over stdio.
//
// On Android the tool set is populated from appkit.Android via
// mcp.AndroidTools; on other platforms it is empty and the gateway reports
// that and exits.
package main

import (
	"fmt"
	"os"

	"github.com/malivvan/appkit/mcp"
)

func main() {
	tools := mcp.AndroidTools()
	if len(tools) == 0 {
		fmt.Fprintln(os.Stderr, "mcpgateway: Android native tools are only available in Android builds")
		return
	}
	srv := &mcp.Server{Name: "appkit-mcpgateway", Version: "1.0.0", Tools: tools}
	if err := srv.Run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "mcpgateway:", err)
		os.Exit(1)
	}
}
