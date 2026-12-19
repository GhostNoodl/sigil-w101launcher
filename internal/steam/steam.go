// Package steam obtains a Steam auth session ticket for the logged-in Steam
// user by calling the steam_api64.dll that ships with the Steam build of the
// game. The login server validates this ticket for Steam installs
// (UserAuthenV3's SteamID / SteamAuthTicket fields); a request that sets
// IsSteamPatcher without one is rejected.
package steam

// Ticket is a live auth session ticket. It stays valid until Close, so keep
// it open until the login server has answered.
type Ticket struct {
	SteamID string // SteamID64, decimal
	Hex     string // ticket bytes, hex-encoded (the form Steam's Web API takes)

	close func()
}
