package prohttp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Keep the chat connection alive while tool rounds are still producing no
// answer text. The first final write joins the heartbeat before writing SSE.
type agentChatToolStream struct {
	http.ResponseWriter
	cancel context.CancelFunc
	done   <-chan struct{}
}

func startAgentChatToolStream(ctx context.Context, w http.ResponseWriter) (*agentChatToolStream, error) {
	writeStreamHeaders(w)
	controller := http.NewResponseController(w)
	send := func() error {
		if _, err := io.WriteString(w, ": working\n\n"); err != nil {
			return err
		}
		return controller.Flush()
	}
	if err := send(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := send(); err != nil {
					return
				}
			}
		}
	}()
	return &agentChatToolStream{ResponseWriter: w, cancel: cancel, done: done}, nil
}

func (s *agentChatToolStream) stop() {
	s.cancel()
	<-s.done
}

func (s *agentChatToolStream) Write(data []byte) (int, error) {
	s.stop()
	return s.ResponseWriter.Write(data)
}

func writeAgentToolError(w http.ResponseWriter, message string) {
	if _, started := w.(*agentChatToolStream); !started {
		modelError(w, http.StatusBadGateway, message)
		return
	}
	payload, _ := json.Marshal(map[string]any{"error": map[string]string{"message": message}})
	_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
}
