package tui

import (
	"fmt"
	"os/exec"
	"runtime"

	tea "github.com/charmbracelet/bubbletea"
)

// browser is the command that opens an address in the default browser.
var browser = func() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}()

// openInBrowser opens an address without waiting for the browser, and keeps
// its messages off the screen.
func openInBrowser(address string) Effect {
	return func(m *Model) tea.Cmd {
		cmd := exec.Command(browser, address)
		if err := cmd.Start(); err != nil {
			m.err = fmt.Errorf("could not open a browser (%v); the address is %s", err, address)
			return nil
		}
		go cmd.Wait()
		return nil
	}
}
