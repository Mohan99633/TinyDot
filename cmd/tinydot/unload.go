package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/Mohan99633/TinyDot/internal/manifest"
)

func unload(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("unload", flag.ContinueOnError)
	port := flags.Int("port", 8080, "local daemon port")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 1 || *port < 1 || *port > 65535 || (flags.NArg() == 1 && !manifest.ValidID(flags.Arg(0))) {
		return errors.New("usage: tinydot unload [--port 8080] [MODEL]")
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/api/v1/models/resident", *port)
	if flags.NArg() == 1 {
		endpoint += "?" + url.Values{"model": {flags.Arg(0)}}.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("contact local TinyDot daemon: %w", err)
	}
	defer resp.Body.Close()
	var reply struct {
		Unloaded *bool  `json:"unloaded"`
		Error    string `json:"error"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&reply)
	if resp.StatusCode != http.StatusOK {
		if err == nil && reply.Error != "" {
			return errors.New(reply.Error)
		}
		return fmt.Errorf("local TinyDot daemon returned HTTP %d", resp.StatusCode)
	}
	if err != nil || reply.Unloaded == nil {
		return errors.New("unexpected unload response from local TinyDot daemon")
	}
	return jsonOutput(map[string]bool{"unloaded": *reply.Unloaded})
}
