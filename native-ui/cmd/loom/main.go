package main

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"loom/frontend"
	"loom/internal/desktop"
	"loom/internal/service"
	nativeui "loom/native-ui"
)

const handoffTimeout = 30 * time.Second

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--native-landing" {
		if err := runNativeLanding(); err != nil {
			log.Fatal(err)
		}
		return
	}
	repoPath, handoff := desktop.ParseLaunchArgs(os.Args[1:])
	if err := desktop.Run(frontend.Assets, desktop.Options{
		InitialRepo:    repoPath,
		SingleInstance: true,
		Handoff:        handoff,
	}); err != nil {
		log.Fatal(err)
	}
}

func runNativeLanding() error {
	mygo.App.SetName("Loom Native Landing")
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}

	repos, listErr := (&service.RepoService{}).ListRecentRepos()
	var window *mygo.Window
	var launchMu sync.Mutex
	launching := false
	showError := func(err error) {
		if err == nil {
			return
		}
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Type: mygo.MessageError, Title: "Loom could not open that repository",
			Message: "Loom could not open the selected repository. The native landing window is still open.",
			Detail:  err.Error(), Buttons: []string{"OK"},
		})
	}
	launch := func(repoPath string) {
		launchMu.Lock()
		if launching {
			launchMu.Unlock()
			return
		}
		launching = true
		launchMu.Unlock()
		go func() {
			err := launchWails(repoPath)
			launchMu.Lock()
			launching = false
			launchMu.Unlock()
			if err != nil {
				showError(err)
				return
			}
			mygo.App.Quit()
		}()
	}
	pickFolder := func(title string) {
		go func() {
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
				Title: title, Directory: true, CreateDirectories: true,
			})
			selected, err := selectedFolder(paths, err)
			if err != nil {
				showError(err)
				return
			}
			if selected == "" {
				return // Cancel leaves the landing window and recent list unchanged.
			}
			launch(selected)
		}()
	}

	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		if window != nil {
			window.Focus()
		}
	})
	mygo.App.WhenReady(func() {
		window = mygo.NewWindow(mygo.WindowOptions{
			Title: "Loom", Width: 1200, Height: 800, MinWidth: 360, MinHeight: 400,
			Content: ui.View(func(c *ui.Context) {
				if listErr != nil {
					ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "Could not load recent repositories").FontSize(16)
						ui.Text(c, "Open a folder to continue.").FontSize(13)
						if ui.Button(c, "Open Folder").Clicked() {
							pickFolder("Open Folder")
						}
					})
					return
				}
				nativeui.Landing(repos, nativeui.LandingActions{
					OpenFolder: func() { pickFolder("Open Folder") },
					CreateRepo: func() { pickFolder("Create New Repo") },
					SelectRepo: launch,
				})(c)
			}),
		})
	})
	return mygo.App.Run()
}

func selectedFolder(paths []string, err error) (string, error) {
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func launchWails(repoPath string) error {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("prepare Wails handoff: %w", err)
	}
	defer listener.Close()

	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return fmt.Errorf("create handoff token: %w", err)
	}
	token := hex.EncodeToString(secret)
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate Loom executable: %w", err)
	}
	cmd := exec.Command(executable,
		"--open-repo", repoPath,
		"--handoff-addr", listener.Addr().String(),
		"--handoff-token", token,
	)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start Wails handoff: %w", err)
	}
	processDone := make(chan error, 1)
	go func() { processDone <- cmd.Wait() }()

	ack := make(chan string, 1)
	acceptDone := make(chan error, 1)
	_ = listener.(*net.TCPListener).SetDeadline(time.Now().Add(handoffTimeout))
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				acceptDone <- err
				return
			}
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			reader := bufio.NewReader(conn)
			gotToken, tokenErr := reader.ReadString('\n')
			status, statusErr := reader.ReadString('\n')
			_ = conn.Close()
			if tokenErr == nil && statusErr == nil && strings.TrimSpace(gotToken) == token {
				ack <- strings.TrimSpace(status)
				return
			}
		}
	}()

	timer := time.NewTimer(handoffTimeout)
	defer timer.Stop()
	select {
	case status := <-ack:
		if status != "opened" && status != "accepted" {
			return fmt.Errorf("Wails rejected the repository handoff: %s", status)
		}
		return nil
	case err := <-processDone:
		if err != nil {
			return fmt.Errorf("Wails handoff process exited before opening the repository: %w", err)
		}
		// A second Wails process exits after forwarding its request. The first
		// process still has to acknowledge it through the loopback listener.
		select {
		case status := <-ack:
			if status != "opened" && status != "accepted" {
				return fmt.Errorf("Wails rejected the repository handoff: %s", status)
			}
			return nil
		case <-timer.C:
			return errors.New("timed out waiting for the running Wails app to accept the repository")
		case err := <-acceptDone:
			return fmt.Errorf("waiting for Wails handoff acknowledgment: %w", err)
		}
	case err := <-acceptDone:
		return fmt.Errorf("waiting for Wails handoff acknowledgment: %w", err)
	case <-timer.C:
		_ = cmd.Process.Kill()
		return errors.New("timed out waiting for Wails to accept the repository")
	}
}
