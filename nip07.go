package main

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	stdjson "encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"fiatjaf.com/nostr"
	"github.com/fatih/color"
)

//go:embed nip07.html
var nip07Page []byte

var _ nostr.Keyer = (*browserSigner)(nil)

// browserSigner is a nostr.Keyer that serves a page over http on localhost, opens it in a browser
// and relays every operation to the NIP-07 extension (window.nostr) running there.
type browserSigner struct {
	url      string
	requests chan *nip07Request

	mu      sync.Mutex
	pending map[string]*nip07Request
	pubkey  *nostr.PubKey
}

type nip07Request struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Params []any  `json:"params"`

	response chan nip07Response
}

type nip07Response struct {
	ID     string             `json:"id"`
	Result stdjson.RawMessage `json:"result"`
	Error  string             `json:"error"`
}

var (
	theBrowserSigner     *browserSigner
	theBrowserSignerErr  error
	theBrowserSignerOnce sync.Once
)

// getBrowserSigner returns a process-wide browserSigner, so commands that gather the keyer
// many times (or on every AUTH) reuse the same page instead of opening a new tab each time.
func getBrowserSigner() (*browserSigner, error) {
	theBrowserSignerOnce.Do(func() {
		theBrowserSigner, theBrowserSignerErr = startBrowserSigner()
	})
	return theBrowserSigner, theBrowserSignerErr
}

func startBrowserSigner() (*browserSigner, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("failed to listen on localhost: %w", err)
	}

	// a random path prefix so other pages in the browser can't talk to this server
	tokenb := make([]byte, 16)
	rand.Read(tokenb)
	token := hex.EncodeToString(tokenb)

	bs := &browserSigner{
		url:      fmt.Sprintf("http://%s/%s/", listener.Addr().String(), token),
		requests: make(chan *nip07Request),
		pending:  make(map[string]*nip07Request),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /"+token+"/{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(nip07Page)
	})
	mux.HandleFunc("GET /"+token+"/next", func(w http.ResponseWriter, r *http.Request) {
		// long-poll: hold the request until we have something to ask or a timeout
		select {
		case req := <-bs.requests:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(req)
		case <-time.After(25 * time.Second):
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		}
	})
	mux.HandleFunc("POST /"+token+"/result", func(w http.ResponseWriter, r *http.Request) {
		var resp nip07Response
		if err := json.NewDecoder(r.Body).Decode(&resp); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		bs.mu.Lock()
		req, ok := bs.pending[resp.ID]
		delete(bs.pending, resp.ID)
		bs.mu.Unlock()
		if ok {
			req.response <- resp
		}
		w.WriteHeader(http.StatusNoContent)
	})

	go http.Serve(listener, mux)

	log(color.CyanString("[nip07]: open %s in a browser with a NIP-07 extension\n"), bs.url)
	openURL(bs.url)

	return bs, nil
}

func openURL(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	cmd.Start()
}

// call sends a request to the page and waits for the extension's answer, decoding it into result.
func (bs *browserSigner) call(ctx context.Context, result any, method string, params ...any) error {
	idb := make([]byte, 8)
	rand.Read(idb)
	req := &nip07Request{
		ID:       hex.EncodeToString(idb),
		Method:   method,
		Params:   params,
		response: make(chan nip07Response, 1),
	}

	bs.mu.Lock()
	bs.pending[req.ID] = req
	bs.mu.Unlock()
	defer func() {
		bs.mu.Lock()
		delete(bs.pending, req.ID)
		bs.mu.Unlock()
	}()

	logverbose("[nip07]: requesting %s\n", method)
	select {
	case bs.requests <- req:
	case <-ctx.Done():
		return fmt.Errorf("browser page didn't pick up %s request (is %s open?): %w", method, bs.url, context.Cause(ctx))
	}

	select {
	case resp := <-req.response:
		if resp.Error != "" {
			return fmt.Errorf("nip07 %s failed: %s", method, resp.Error)
		}
		if err := json.Unmarshal(resp.Result, result); err != nil {
			return fmt.Errorf("nip07 %s returned invalid result: %w", method, err)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("nip07 %s got no answer: %w", method, context.Cause(ctx))
	}
}

func (bs *browserSigner) GetPublicKey(ctx context.Context) (nostr.PubKey, error) {
	bs.mu.Lock()
	if bs.pubkey != nil {
		defer bs.mu.Unlock()
		return *bs.pubkey, nil
	}
	bs.mu.Unlock()

	var pk nostr.PubKey
	if err := bs.call(ctx, &pk, "getPublicKey"); err != nil {
		return nostr.ZeroPK, err
	}

	bs.mu.Lock()
	bs.pubkey = &pk
	bs.mu.Unlock()
	return pk, nil
}

func (bs *browserSigner) SignEvent(ctx context.Context, evt *nostr.Event) error {
	if evt.Tags == nil {
		evt.Tags = nostr.Tags{}
	}

	var signed nostr.Event
	if err := bs.call(ctx, &signed, "signEvent", map[string]any{
		"kind":       evt.Kind,
		"content":    evt.Content,
		"tags":       evt.Tags,
		"created_at": evt.CreatedAt,
	}); err != nil {
		return err
	}

	// don't trust the extension to have kept our event unchanged: recompute the id over our own
	// fields and check that the signature it gave us matches that
	evt.PubKey = signed.PubKey
	evt.ID = evt.GetID()
	evt.Sig = signed.Sig
	if evt.ID != signed.ID {
		return fmt.Errorf("nip07 extension returned a different event than the one requested")
	}
	if !evt.VerifySignature() {
		return fmt.Errorf("nip07 extension returned an invalid signature")
	}

	bs.mu.Lock()
	if bs.pubkey == nil {
		bs.pubkey = &signed.PubKey
	}
	bs.mu.Unlock()
	return nil
}

func (bs *browserSigner) Encrypt(ctx context.Context, plaintext string, recipient nostr.PubKey) (string, error) {
	var res string
	err := bs.call(ctx, &res, "nip44.encrypt", recipient.Hex(), plaintext)
	return res, err
}

func (bs *browserSigner) Decrypt(ctx context.Context, base64ciphertext string, sender nostr.PubKey) (string, error) {
	var res string
	err := bs.call(ctx, &res, "nip44.decrypt", sender.Hex(), base64ciphertext)
	return res, err
}

func (bs *browserSigner) Nip04Encrypt(ctx context.Context, plaintext string, recipient nostr.PubKey) (string, error) {
	var res string
	err := bs.call(ctx, &res, "nip04.encrypt", recipient.Hex(), plaintext)
	return res, err
}

func (bs *browserSigner) Nip04Decrypt(ctx context.Context, ciphertext string, sender nostr.PubKey) (string, error) {
	var res string
	err := bs.call(ctx, &res, "nip04.decrypt", sender.Hex(), ciphertext)
	return res, err
}
