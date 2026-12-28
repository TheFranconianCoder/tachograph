package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// RequestHandler executes one API request on behalf of the GUI child without
// going through the loopback HTTP listener.
type RequestHandler func(RPCRequest) (string, error)

// GUIProcess supervises at most one Wails GUI child process. The child is
// launched on demand and exits when its window closes, so every open starts a
// fresh UI process while the tray supervisor keeps the recorder running.
type GUIProcess struct {
	mu        sync.Mutex
	writeMu   sync.Mutex
	exe       string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	stopping  bool
	onRequest RequestHandler
	onStart   func()
	onExit    func()
	onEvent   func(GUIEvent)
}

// NewGUIProcess creates a supervisor for the Wails GUI child executable. The
// child talks to the supervisor exclusively over stdin/stdout: commands and API
// responses arrive on stdin, API requests leave on stdout.
func NewGUIProcess(exe string, onRequest RequestHandler, onStart, onExit func()) *GUIProcess {
	return &GUIProcess{
		exe:       exe,
		onRequest: onRequest,
		onStart:   onStart,
		onExit:    onExit,
	}
}

// SetEventHandler installs the callback for JSON lifecycle events emitted by
// the GUI child on stdout.
func (p *GUIProcess) SetEventHandler(onEvent func(GUIEvent)) {
	p.mu.Lock()
	p.onEvent = onEvent
	p.mu.Unlock()
}

// Open launches the GUI or focuses it when it is already running.
func (p *GUIProcess) Open() {
	go p.activate()
}

func (p *GUIProcess) activate() {
	if p.Running() {
		if err := p.Send(`{"type":"focus"}`); err != nil {
			log.Printf("focus GUI: %v", err)
		}

		return
	}
	p.launch()
}

// Running reports whether a GUI child process is active.
func (p *GUIProcess) Running() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.cmd != nil
}

func (p *GUIProcess) launch() {
	p.mu.Lock()
	if p.cmd != nil {
		p.mu.Unlock()

		return
	}
	exe := p.exe
	if strings.TrimSpace(exe) == "" {
		var err error
		exe, err = os.Executable()
		if err != nil {
			p.mu.Unlock()
			log.Printf("locate executable: %v", err)

			return
		}
	}
	cmd := exec.CommandContext(context.Background(), exe, GUIFlag)
	cmd.Env = append(os.Environ(), TrayEnv+"=1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		p.mu.Unlock()
		log.Printf("create GUI stdin: %v", err)

		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		p.mu.Unlock()
		log.Printf("create GUI stdout: %v", err)

		return
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		p.mu.Unlock()
		log.Printf("start GUI: %v", err)

		return
	}
	p.cmd = cmd
	p.stdin = stdin
	p.stopping = false
	onStart := p.onStart
	p.mu.Unlock()
	go p.readOutput(stdout)
	go p.wait(cmd)
	if onStart != nil {
		onStart()
	}
}

// Send writes one newline-delimited frame to the GUI process.
func (p *GUIProcess) Send(command string) error {
	p.mu.Lock()
	stdin := p.stdin
	p.mu.Unlock()
	if stdin == nil {
		return errors.New("GUI is not running")
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_, err := io.WriteString(stdin, command+"\n")

	return err
}

func (p *GUIProcess) readOutput(stdout io.Reader) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), MaxMessageSize)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "{") {
			var request RPCRequest
			if err := json.Unmarshal([]byte(line), &request); err == nil && request.Type == MessageRequest && request.ID != 0 {
				go p.handleRequest(request)

				continue
			}
			var event GUIEvent
			if err := json.Unmarshal([]byte(line), &event); err == nil && event.Event != "" {
				p.mu.Lock()
				handler := p.onEvent
				p.mu.Unlock()
				if handler != nil {
					handler(event)
				}

				continue
			}
		}
		log.Printf("GUI: %s", line)
	}
}

func (p *GUIProcess) handleRequest(request RPCRequest) {
	response := RPCResponse{
		Type: MessageResponse,
		ID:   request.ID,
	}
	if p.onRequest == nil {
		response.Error = "tachograph supervisor is unavailable"
	} else if body, err := p.onRequest(request); err != nil {
		response.Error = err.Error()
	} else {
		response.OK = true
		response.Body = body
	}
	payload, err := json.Marshal(response)
	if err != nil {
		log.Printf("encode GUI response: %v", err)

		return
	}
	if err := p.Send(string(payload)); err != nil {
		log.Printf("send GUI response: %v", err)
	}
}

func (p *GUIProcess) wait(cmd *exec.Cmd) {
	err := cmd.Wait()
	p.mu.Lock()
	stopping := p.stopping
	if p.cmd == cmd {
		p.cmd = nil
		p.stdin = nil
		p.stopping = false
	}
	onExit := p.onExit
	p.mu.Unlock()
	if onExit != nil {
		onExit()
	}
	if err != nil && !stopping {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() != 0 {
			log.Printf("GUI process exited: %v", err)
		}
	}
}

// Stop terminates the GUI child process if running.
func (p *GUIProcess) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd != nil {
		p.stopping = true
		//nolint:errcheck // best-effort termination on shutdown
		_ = p.cmd.Process.Kill()
	}
}
