package main

import (
	"encoding/json"
	"errors"
	"flag"
	"os"

	"bbflow/internal/client"
	pb "bbflow/internal/gen/bbflow/v1"
	rpc "bbflow/internal/gen/bbflow/v1/bbflowv1connect"
)

func query(target client.Target, args []string) error {
	flags := flag.NewFlagSet("query", flag.ContinueOnError)
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("provide one quoted SQL query, for example: bbflow query \"SELECT * FROM sessions\"")
	}
	result, err := client.Call(target, rpc.WorkspaceServiceClient.Query, &pb.QueryRequest{Sql: flags.Arg(0)})
	if err != nil {
		return err
	}
	rows := make([]json.RawMessage, len(result.Rows))
	for i, row := range result.Rows {
		rows[i] = row
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		Columns   []string          `json:"columns"`
		Rows      []json.RawMessage `json:"rows"`
		Truncated bool              `json:"truncated"`
	}{result.Columns, rows, result.Truncated})
}
