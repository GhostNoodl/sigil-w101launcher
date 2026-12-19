//go:build windows

package steam

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ISteamUser interface versions, newest first. The flat accessor's name
// carries the version the DLL was built with, and the game's DLL changes
// with SDK updates, so probe for whichever one it exports.
var steamUserVersions = []string{"v023", "v022", "v021", "v020", "v019", "v018", "v017"}

// settleTime lets Steam register the new ticket with its backend before the
// login server asks Steam to validate it; a ticket used the instant it is
// issued can be refused.
const settleTime = 750 * time.Millisecond

// Open initializes the Steam API from the install's steam_api64.dll and
// requests an auth session ticket for the current Steam user. Steam must be
// running and logged in. Call Close once the login has completed.
func Open(installDir, appID string) (*Ticket, error) {
	dllPath := filepath.Join(installDir, "Bin", "steam_api64.dll")
	if _, err := os.Stat(dllPath); err != nil {
		return nil, fmt.Errorf("steam_api64.dll not found in %s", filepath.Dir(dllPath))
	}

	// Steam identifies the app from these when there is no steam_appid.txt.
	os.Setenv("SteamAppId", appID)
	os.Setenv("SteamGameId", appID)

	dll, err := windows.LoadDLL(dllPath)
	if err != nil {
		return nil, fmt.Errorf("loading steam_api64.dll: %w", err)
	}

	if err := initAPI(dll); err != nil {
		dll.Release()
		return nil, err
	}
	shutdown := func() {
		if p, err := dll.FindProc("SteamAPI_Shutdown"); err == nil {
			p.Call()
		}
		dll.Release()
	}

	t, err := requestTicket(dll)
	if err != nil {
		shutdown()
		return nil, err
	}
	cancel := t.close
	t.close = func() {
		cancel()
		shutdown()
	}
	return t, nil
}

// Close cancels the ticket and shuts the Steam API down. Nil-safe.
func (t *Ticket) Close() {
	if t != nil && t.close != nil {
		t.close()
		t.close = nil
	}
}

func initAPI(dll *windows.DLL) error {
	notRunning := errors.New("could not connect to Steam (is Steam running and logged in?)")

	// SDK 1.58+ exports SteamAPI_InitFlat, returning ESteamAPIInitResult
	// (0 = OK) and an error message; older DLLs only have SteamAPI_Init.
	if p, err := dll.FindProc("SteamAPI_InitFlat"); err == nil {
		var msg [1024]byte
		r, _, _ := p.Call(uintptr(unsafe.Pointer(&msg[0])))
		if uint32(r) != 0 {
			return fmt.Errorf("%w: %s", notRunning, windows.ByteSliceToString(msg[:]))
		}
		return nil
	}
	p, err := dll.FindProc("SteamAPI_Init")
	if err != nil {
		return errors.New("steam_api64.dll has no SteamAPI_Init export")
	}
	if r, _, _ := p.Call(); byte(r) == 0 { // C++ bool: only the low byte is defined
		return notRunning
	}
	return nil
}

func requestTicket(dll *windows.DLL) (*Ticket, error) {
	var user uintptr
	for _, v := range steamUserVersions {
		if p, err := dll.FindProc("SteamAPI_SteamUser_" + v); err == nil {
			user, _, _ = p.Call()
			break
		}
	}
	if user == 0 {
		return nil, errors.New("steam_api64.dll does not expose a supported ISteamUser interface")
	}

	getID, err := dll.FindProc("SteamAPI_ISteamUser_GetSteamID")
	if err != nil {
		return nil, err
	}
	getTicket, err := dll.FindProc("SteamAPI_ISteamUser_GetAuthSessionTicket")
	if err != nil {
		return nil, err
	}

	steamID, _, _ := getID.Call(user)
	if steamID == 0 {
		return nil, errors.New("Steam returned no user ID (not logged in?)")
	}

	// The trailing nil is the SteamNetworkingIdentity parameter newer SDKs
	// added; older ones take four arguments and ignore the extra register.
	var (
		buf  [4096]byte
		size uint32
	)
	handle, _, _ := getTicket.Call(user,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)),
		uintptr(unsafe.Pointer(&size)), 0)
	if uint32(handle) == 0 || size == 0 || int(size) > len(buf) {
		return nil, errors.New("Steam did not issue an auth ticket")
	}

	if run, err := dll.FindProc("SteamAPI_RunCallbacks"); err == nil {
		for deadline := time.Now().Add(settleTime); time.Now().Before(deadline); {
			run.Call()
			time.Sleep(50 * time.Millisecond)
		}
	} else {
		time.Sleep(settleTime)
	}

	return &Ticket{
		SteamID: strconv.FormatUint(uint64(steamID), 10),
		Hex:     hex.EncodeToString(buf[:size]),
		close: func() {
			if p, err := dll.FindProc("SteamAPI_ISteamUser_CancelAuthTicket"); err == nil {
				p.Call(user, handle)
			}
		},
	}, nil
}
