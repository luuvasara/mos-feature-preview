// mos-feature-preview puts changes that are waiting to be merged into MOS onto a released MOS, and
// takes them away again. Run without arguments for the commands.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"mos-feature-preview/internal/engine"
	"mos-feature-preview/needs"
)

// version is set by build.sh from page/plugin.config.js.
var version = "dev"

const (
	self   = "/usr/bin/plugins/mos-feature-preview"
	setDir = "/usr/share/mos-feature-preview"
	socket = "/run/mos-api.sock"
	usage  = `mos-feature-preview status            what is on this system, as JSON (the page reads this)
mos-feature-preview report            the same as text, to put into a fault report
mos-feature-preview set 1|0 [confirm]   1: patched; 0: plain MOS
mos-feature-preview uninstall         stock MOS again (MOS calls this)
mos-feature-preview boot | verify     called by MOS at its start
`
)

func load() (*engine.Engine, error) {
	e := &engine.Engine{Root: "/", Blobs: os.DirFS(setDir + "/blobs")}
	b, err := os.ReadFile(setDir + "/manifest.json")
	if err == nil {
		err = json.Unmarshal(b, &e.M)
	}
	if err != nil {
		err = fmt.Errorf("the set of this package cannot be read, install it again: %w", err)
	}
	return e, err
}

type status struct {
	Plugin  string `json:"plugin"`
	MOS     string `json:"mos"`
	MadeFor string `json:"made_for"`
	Unfit   string `json:"unfit,omitempty"`
	Chosen  int    `json:"chosen"`
	Applied int    `json:"applied"`
	Blocked string `json:"blocked,omitempty"`
	Driver  string `json:"driver,omitempty"`
	// switched on, but something of the set is not in place, so it is not what was tested
	Incomplete bool             `json:"incomplete"`
	Levels     []engine.Level   `json:"levels"`
	Guards     [][]engine.Guard `json:"guards"` // by target level
	Changed    []string         `json:"changed_files"`
	Changes    []engine.Change  `json:"changes"`
	Backup     string           `json:"settings_copy,omitempty"`
	Off        string           `json:"off_file,omitempty"`
}

func look(e *engine.Engine) (status, error) {
	s, err := e.Settings()
	if err != nil {
		return status{}, err
	}
	mos, err := needs.MOS("/")
	if err != nil {
		return status{}, err
	}
	st := status{Plugin: version, MOS: mos, MadeFor: e.M.Release, Chosen: s.Level, Applied: e.Applied(), Blocked: s.Blocked, Levels: e.M.Levels, Changed: []string{}, Changes: e.M.Changes, Backup: e.Backup(), Off: e.Off()}
	if err := e.Release(); err != nil {
		st.Unfit = err.Error()
	}
	for target := range e.M.Levels {
		st.Guards = append(st.Guards, e.Guards(target))
	}
	if st.Applied > 0 {
		for _, f := range e.M.Files {
			if f.Level[st.Applied-1] != f.Stock {
				st.Changed = append(st.Changed, "/"+f.Path)
			}
		}
	}
	st.Incomplete, st.Driver = e.DriverState()
	return st, nil
}

func report(w io.Writer, st status) {
	name := func(n int) string {
		if n == 0 {
			return "stock"
		}
		if n <= len(st.Levels) {
			return strconv.Itoa(n) + " (" + st.Levels[n-1].Name + ")"
		}
		return strconv.Itoa(n)
	}
	if st.Applied > 0 {
		fmt.Fprintln(w, "THIS SYSTEM RUNS CHANGED MOS FILES. Report faults to https://github.com/luuvasara/mos-feature-preview/issues first, not to MOS, and try again with it off.")
	} else {
		fmt.Fprintln(w, "This system runs the MOS files of its release as far as Feature Preview is concerned.")
	}
	fmt.Fprintf(w, "Feature Preview %s, made for MOS %s, running on MOS %s\nchosen: %s\non the system: %s\n", st.Plugin, st.MadeFor, st.MOS, name(st.Chosen), name(st.Applied))
	if st.Incomplete {
		fmt.Fprintln(w, "INCOMPLETE: this is not the tested set, see the note on the parity driver.")
	}
	for _, s := range []string{st.Unfit, st.Blocked, st.Driver} {
		if s != "" {
			fmt.Fprintln(w, "note: "+s)
		}
	}
	if st.Backup != "" {
		fmt.Fprintln(w, "copy of the settings from before: "+st.Backup)
	}
	for _, c := range st.Changes {
		if c.Level <= st.Applied {
			fmt.Fprintf(w, "change %s: %s\n", c.ID, c.What)
		}
	}
	for _, f := range st.Changed {
		fmt.Fprintln(w, "changed: "+f)
	}
}

// later starts the part that restarts services on its own, so that the caller can answer first. It
// gets no file of the caller: MOS waits for those to close.
func later(args ...string) error {
	c := exec.Command(self, append([]string{"effects"}, args...)...)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Env = []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/root"}
	return c.Start()
}

// mark puts into the syslog that this MOS is patched; MOS's diagnostics archive holds the syslog.
func mark(e *engine.Engine) {
	level := e.Applied()
	if level == 0 {
		command("/usr/bin/logger", "-t", "feature-preview", "plain MOS files")
		return
	}
	var ids []string
	for _, c := range e.M.Changes {
		if c.Level <= level {
			ids = append(ids, c.ID)
		}
	}
	command("/usr/bin/logger", "-t", "feature-preview", "CHANGED MOS "+e.M.Release+", level "+strconv.Itoa(level)+", changes: "+strings.Join(ids, " "))
	if wrong, note := e.DriverState(); wrong {
		command("/usr/bin/logger", "-t", "feature-preview", note)
	}
}

// wants says which services have to follow a change of these files.
func wants(changed []string) (w []string) {
	for _, p := range changed {
		for prefix, name := range map[string]string{
			"usr/local/lib/mos-api/": "api", "usr/local/bin/mos-cron_update": "cron", "etc/nginx/": "nginx",
		} {
			if strings.HasPrefix(p, prefix) && !slices.Contains(w, name) {
				w = append(w, name)
			}
		}
	}
	slices.Sort(w)
	return w
}

func healthy(wait time.Duration) bool {
	c := http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}
	for end := time.Now().Add(wait); ; time.Sleep(2 * time.Second) {
		r, err := c.Get("http://mos/health")
		if err == nil {
			r.Body.Close()
			if r.StatusCode == http.StatusOK {
				return true
			}
		}
		if time.Now().After(end) {
			return false
		}
	}
}

func command(args ...string) {
	c := exec.Command(args[0], args[1:]...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		fmt.Fprintln(os.Stderr, strings.Join(args, " ")+": "+err.Error())
	}
}

func restartAPI() bool {
	pid, _ := os.ReadFile("/run/mos-api.pid") // no file: nothing to wait for
	command("/etc/init.d/api", "stop")
	if n, err := strconv.Atoi(strings.TrimSpace(string(pid))); err == nil && n > 1 {
		for i := 0; i < 60 && syscall.Kill(n, 0) == nil; i++ {
			time.Sleep(500 * time.Millisecond)
		}
	}
	command("/etc/init.d/api", "start")
	return healthy(2 * time.Minute)
}

func follow(w []string) {
	if slices.Contains(w, "cron") {
		command("/usr/local/bin/mos-cron_update")
	}
	if slices.Contains(w, "nginx") {
		// nginx.conf is made from mos.conf only when nginx starts: a reload would keep the old one
		command("/etc/init.d/nginx", "restart")
	}
}

func notify(msg string) {
	fmt.Println(msg)
	command("/usr/local/bin/notify", "-t", "Feature Preview", "-m", msg, "-p", "alert")
}

// failed puts stock back after the API did not answer, and starts it again.
func failed(e *engine.Engine, reason string) {
	unlock, err := e.Lock()
	if err != nil {
		notify(reason + "; stock could not be put back: " + err.Error())
		return
	}
	defer unlock()
	changed, msg := e.Fail(reason)
	follow(wants(changed))
	if !restartAPI() {
		msg += ". The API still does not answer: restart the server"
	}
	notify(msg)
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	e, err := load()
	if err != nil {
		return err
	}
	switch args[0] {
	case "status", "report":
		st, err := look(e)
		if err != nil {
			return err
		}
		if args[0] == "report" {
			report(os.Stdout, st)
			return nil
		}
		return json.NewEncoder(os.Stdout).Encode(st)
	case "set":
		if len(args) < 2 {
			return errors.New("set needs a level, ex. set 1")
		}
		level, err := strconv.Atoi(args[1])
		if err != nil {
			return errors.New("the level is a number, ex. 0 for stock")
		}
		changed, err := e.Set(level, len(args) > 2 && args[2] == "confirm")
		w := wants(changed)
		if len(w) > 0 {
			if lerr := later(w...); lerr != nil {
				return errors.Join(err, fmt.Errorf("the services could not be restarted, restart the server: %w", lerr))
			}
		}
		if len(changed) > 0 {
			mark(e)
		}
		if err == nil {
			fmt.Printf("Done. %d files changed.\n", len(changed))
			if b := e.Backup(); level > 0 && b != "" {
				fmt.Println("A copy of the settings from before the first switch-on is in " + b + ".")
			}
		}
		return err
	case "boot":
		if msg := e.Boot(); msg != "" {
			notify(msg)
		}
		mark(e)
		return nil
	case "verify":
		if !e.Trying() {
			return nil
		}
		if !healthy(3 * time.Minute) {
			failed(e, "the API did not answer after the start")
			return e.Confirmed()
		}
		// confirmed first: a restart while the rest runs must not count as a failed start
		err := e.Confirmed()
		if e.Applied() > 0 {
			follow([]string{"cron"})
		}
		if wrong, note := e.DriverState(); wrong {
			notify(note)
		}
		return err
	case "uninstall":
		changed, says, err := e.Uninstall()
		if len(says) > 0 {
			notify(strings.Join(says, " "))
		}
		if w := wants(changed); len(w) > 0 {
			err = errors.Join(err, later(append([]string{"after-uninstall"}, w...)...))
		}
		return err
	case "effects":
		w := args[1:]
		time.Sleep(2 * time.Second) // the answer to the page goes out first
		if len(w) > 0 && w[0] == "after-uninstall" {
			// MOS runs the removal inside the API: wait until it is over
			for i := 0; i < 300; i++ {
				if _, err := os.Stat(self); errors.Is(err, fs.ErrNotExist) {
					break
				}
				time.Sleep(time.Second)
			}
			time.Sleep(3 * time.Second)
			w = w[1:]
		}
		follow(w)
		if slices.Contains(w, "api") && !restartAPI() {
			failed(e, "the API did not answer after the change")
		}
		return nil
	}
	return fmt.Errorf("unknown command %q\n%s", args[0], usage)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
