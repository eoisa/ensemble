// Package voice runs a bounded, authenticated WebRTC dictation session.
// PCM and provisional text live only in memory. There is no action interface.
package voice

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/webrtc/v4"
)

const maxAudio = 30 * 16000 * 2

type Transcribe func(context.Context, []byte) (string, error)
type Relay struct {
	Transcribe Transcribe
	Root       context.Context
	Local      bool
	mu         sync.Mutex
	active     map[string]*slot
}
type slot struct {
	id     string
	cancel context.CancelFunc
}

type Packet struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

func WAV(pcm []byte) []byte {
	var b bytes.Buffer
	write := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	write(uint32(36 + len(pcm)))
	b.WriteString("WAVEfmt ")
	write(uint32(16))
	write(uint16(1))
	write(uint16(1))
	write(uint32(16000))
	write(uint32(32000))
	write(uint16(2))
	write(uint16(16))
	b.WriteString("data")
	write(uint32(len(pcm)))
	b.Write(pcm)
	return b.Bytes()
}
func LocalWhisper(bin, model string) (Transcribe, error) {
	if !filepath.IsAbs(bin) || !filepath.IsAbs(model) {
		return nil, errors.New("voice paths must be absolute")
	}
	for _, p := range []string{bin, model} {
		f, err := os.Stat(p)
		if err != nil || !f.Mode().IsRegular() || (p == bin && f.Mode().Perm()&0111 == 0) {
			return nil, errors.New("voice binary or model unavailable")
		}
	}
	return func(ctx context.Context, pcm []byte) (string, error) {
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(c, bin, "-m", model, "-nt", "-np", "-ng", "-t", "3", "-l", "en", "-otxt", "-of", "-", "-f", "-")
		cmd.Env = []string{"LANG=C"}
		cmd.Dir = filepath.Dir(model)
		cmd.Stdin = bytes.NewReader(WAV(pcm))
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			return "", errors.New("voice transcription failed")
		}
		v := strings.TrimSpace(out.String())
		if len(v) > 4000 {
			return "", errors.New("transcript too long")
		}
		return v, nil
	}, nil
}
func (r *Relay) Answer(key, id, sdp string, authorized func(context.Context) bool) (answer string, err error) {
	if r == nil || r.Transcribe == nil || len(sdp) > 32768 || strings.Count(sdp, "\nm=application ") != 1 || strings.Count(sdp, "\nm=") != 1 || strings.ContainsAny(strings.ReplaceAll(sdp, "\r\n", ""), "\r\n\x00") || authorized == nil || key == "" || id == "" || r.Root == nil || !authorized(r.Root) {
		return "", errors.New("invalid data-only offer")
	}
	r.mu.Lock()
	if r.active == nil {
		r.active = make(map[string]*slot)
	}
	if r.active[key] != nil || len(r.active) >= 4 {
		r.mu.Unlock()
		return "", errors.New("voice capacity busy")
	}
	ctx, cancel := context.WithTimeout(r.Root, 55*time.Second)
	live := &slot{id, cancel}
	r.active[key] = live
	r.mu.Unlock()
	var settings webrtc.SettingEngine
	settings.SetLite(true)
	settings.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	settings.SetIncludeLoopbackCandidate(r.Local)
	settings.SetICETimeouts(5*time.Second, 10*time.Second, 2*time.Second)
	// The passive side does not take arbitrary remote ICE destinations from
	// a client. Only use peer-reflexive candidates from the inbound handshake.
	if r.Local {
		settings.SetIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
		settings.SetRemoteIPFilter(func(ip net.IP) bool { return ip.IsLoopback() })
	}
	api := webrtc.NewAPI(webrtc.WithSettingEngine(settings))
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		cancel()
		r.remove(key, live)
		return "", err
	}
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		defer func() { cancel(); _ = pc.Close(); r.remove(key, live) }()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !authorized(ctx) {
					return
				}
			}
		}
	}()
	defer func() {
		if err != nil {
			cancel()
		}
	}()
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateClosed || st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateDisconnected {
			cancel()
		}
	})
	var taken atomic.Bool
	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		if dc.Label() != "ensemble-voice-v1" || !dc.Ordered() || !taken.CompareAndSwap(false, true) {
			cancel()
			return
		}
		dc.OnClose(cancel)
		r.consume(ctx, cancel, dc, authorized)
	})
	var lines []string
	for _, line := range strings.Split(sdp, "\r\n") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "a=candidate") || strings.HasPrefix(line, "a=end-of-candidates") {
			continue
		}
		lines = append(lines, line)
	}
	if err = pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: strings.Join(lines, "\r\n")}); err != nil {
		return "", err
	}
	a, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	ready := webrtc.GatheringCompletePromise(pc)
	if err = pc.SetLocalDescription(a); err != nil {
		return "", err
	}
	select {
	case <-ready:
		if pc.LocalDescription() == nil {
			return "", errors.New("voice session closed")
		}
		return pc.LocalDescription().SDP, nil
	case <-time.After(4 * time.Second):
		return "", errors.New("voice connection timeout")
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// End may race a channel shutdown or a new connection. A stale release
// must never terminate a later utterance for the same principal.
func (r *Relay) End(key, id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.active[key]; ok && s.id == id {
		s.cancel()
		delete(r.active, key)
	}
}
func (r *Relay) remove(key string, s *slot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active[key] == s {
		delete(r.active, key)
	}
}
func (r *Relay) consume(ctx context.Context, cancel context.CancelFunc, dc *webrtc.DataChannel, authorized func(context.Context) bool) {
	// One ordered channel, one utterance, at most six provisional transcriptions.
	var mu sync.Mutex
	samples := make([]byte, 0, maxAudio)
	next := 4 * 32000
	finished := false
	var processing atomic.Bool
	send := func(kind, text string) {
		b, _ := json.Marshal(Packet{kind, text})
		if dc.SendText(string(b)) != nil {
			cancel()
		}
	}
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		mu.Lock()
		defer mu.Unlock()
		if msg.IsString && string(msg.Data) == "cancel" {
			cancel()
			return
		}
		if finished {
			return
		}
		if !msg.IsString {
			if len(msg.Data) < 128 || len(msg.Data) > 16384 || len(msg.Data)%2 != 0 || len(samples)+len(msg.Data) > maxAudio {
				cancel()
				return
			}
			samples = append(samples, msg.Data...)
			if len(samples) >= next && processing.CompareAndSwap(false, true) {
				next += 5 * 32000
				part := bytes.Clone(samples)
				go func() {
					defer processing.Store(false)
					text, err := r.Transcribe(ctx, part)
					if err != nil || text == "" || !authorized(ctx) {
						return
					}
					mu.Lock()
					defer mu.Unlock()
					if !finished {
						send("partial", text)
					}
				}()
			}
			return
		}
		if string(msg.Data) != "finish" {
			cancel()
			return
		}
		finished = true
		if len(samples) < 8000 {
			send("error", "No speech received. Try a longer phrase.")
			return
		}
		go func() {
			text, err := r.Transcribe(ctx, samples)
			if !authorized(ctx) {
				cancel()
				return
			}
			if err != nil || text == "" {
				send("error", "No transcript available. Try again or type your request.")
				return
			}
			send("final", text)
		}()
	})
}
