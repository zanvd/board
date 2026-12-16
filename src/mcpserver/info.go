package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func (s *Server) addInfoTools() {
	addTool(s, &mcp.Tool{
		Name: "info",
		Description: "Shows the running board version, the path of its database, and the allowed statuses and " +
			"link kinds, each with its value and label.",
		Annotations: readOnly(),
	}, s.info)
}

func (s *Server) info(context.Context, struct{}) (infoJSON, error) {
	return toInfo(s.deps.Version, s.deps.DBPath), nil
}
