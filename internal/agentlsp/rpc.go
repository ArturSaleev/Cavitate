package agentlsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const maxMessage = 8 << 20

type rpcError struct {
	Code int `json:"code"`
}

func (e *rpcError) Error() string {
	return fmt.Sprintf("language server rejected the request (LSP %d)", e.Code)
}

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

type client struct {
	in      io.Writer
	out     *bufio.Reader
	counter int
	lang    language
	folders []map[string]string
}

func (c *client) write(fields map[string]any) error {
	fields["jsonrpc"] = "2.0"
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(c.in, "Content-Length: %d\r\n\r\n", len(data)); err != nil {
		return err
	}
	_, err = c.in.Write(data)
	return err
}

func (c *client) read() (message, error) {
	length := -1
	for range 16 {
		line, err := c.out.ReadSlice('\n')
		if err != nil {
			return message{}, err
		}
		header := strings.TrimSpace(string(line))
		if header == "" {
			if length < 0 || length > maxMessage {
				break
			}
			data := make([]byte, length)
			if _, err := io.ReadFull(c.out, data); err != nil {
				return message{}, err
			}
			var msg message
			err := json.Unmarshal(data, &msg)
			return msg, err
		}
		key, value, ok := strings.Cut(header, ":")
		if ok && strings.EqualFold(key, "Content-Length") {
			if length != -1 {
				break
			}
			length, err = strconv.Atoi(strings.TrimSpace(value))
			if err != nil || length < 0 {
				break
			}
		}
	}
	return message{}, errors.New("invalid LSP message header")
}

func (c *client) notify(method string, params any) error {
	return c.write(map[string]any{"method": method, "params": params})
}

func (c *client) request(method string, params any) (json.RawMessage, error) {
	c.counter++
	id := c.counter
	if err := c.write(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	for {
		msg, err := c.read()
		if err != nil {
			return nil, err
		}
		if msg.Method != "" && len(msg.ID) > 0 {
			if err := c.respond(msg); err != nil {
				return nil, err
			}
			continue
		}
		if msg.Method != "" || string(msg.ID) != strconv.Itoa(id) {
			continue
		}
		if msg.Error != nil {
			return nil, msg.Error
		}
		return msg.Result, nil
	}
}

func (c *client) respond(msg message) error {
	reply := map[string]any{"id": msg.ID}
	switch msg.Method {
	case "workspace/workspaceFolders":
		reply["result"] = c.folders
	case "workspace/configuration":
		var params struct {
			Items []struct{ Section string } `json:"items"`
		}
		_ = json.Unmarshal(msg.Params, &params)
		items := make([]any, len(params.Items))
		for i, item := range params.Items {
			items[i] = c.lang.configuration(item.Section)
		}
		reply["result"] = items
	case "window/workDoneProgress/create", "client/registerCapability", "client/unregisterCapability":
		reply["result"] = nil
	case "workspace/applyEdit":
		reply["result"] = map[string]any{"applied": false}
	default:
		reply["error"] = map[string]any{"code": -32601, "message": "method not supported"}
	}
	return c.write(reply)
}

// rust-analyzer can return empty results before its initial workspace load.
func (c *client) waitForRustIndex() error {
	for {
		msg, err := c.read()
		if err != nil {
			return err
		}
		if msg.Method != "" && len(msg.ID) > 0 {
			if err := c.respond(msg); err != nil {
				return err
			}
		} else if msg.Method == "experimental/serverStatus" {
			var status struct{ Quiescent bool }
			if json.Unmarshal(msg.Params, &status) == nil && status.Quiescent {
				return nil
			}
		}
	}
}
