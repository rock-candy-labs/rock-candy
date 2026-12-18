package tui

import (
	"os"
	"os/exec"
	"sync"
)

// bell plays the system's sound when it can, since terminals and multiplexers
// often silence the terminal bell. Without a player, it rings the bell.
// ROCK_CANDY_BELL=terminal always rings the bell, and off stays silent.
func bell() {
	switch os.Getenv("ROCK_CANDY_BELL") {
	case "off":
		return
	case "terminal":
		os.Stdout.WriteString("\a")
		return
	}
	soundOnce.Do(func() { sound = findSound() })
	if sound == nil {
		os.Stdout.WriteString("\a")
		return
	}
	cmd := exec.Command(sound[0], sound[1:]...)
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

var (
	soundOnce sync.Once
	sound     []string
)

// findSound picks a player and a sound that come with the system.
func findSound() []string {
	candidates := [][]string{
		{"afplay", "/System/Library/Sounds/Glass.aiff"},                  // macOS
		{"pw-play", "/usr/share/sounds/freedesktop/stereo/complete.oga"}, // PipeWire
		{"paplay", "/usr/share/sounds/freedesktop/stereo/complete.oga"},  // PulseAudio
		{"canberra-gtk-play", "-i", "complete"},
		{"aplay", "-q", "/usr/share/sounds/alsa/Front_Center.wav"},
	}
	for _, c := range candidates {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		if file := c[len(c)-1]; file[0] == '/' {
			if _, err := os.Stat(file); err != nil {
				continue
			}
		}
		return c
	}
	return nil
}
