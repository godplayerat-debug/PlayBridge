package main

// Wire protocol (TCP, all integers big-endian):
//
//	hello (client->host): one JSON line {"v":1,"name":..,"token":..|"code":..,"w":..,"h":..,"fps":..,"kbps":..}
//	reply (host->client): one JSON line {"ok":true,"token":..,"w":..,"h":..,"enc":..} or {"ok":false,"err":..}
//	then framed messages both ways: [type u8][len u32][payload]
const (
	MsgVideo    = 1  // host->client: one H.264 access unit, Annex-B
	MsgPing     = 2  // host->client: 8-byte unix-nano timestamp
	MsgInput    = 10 // client->host: input event (see input.go)
	MsgPong     = 12 // client->host: echoes ping payload
	MsgKeyframe = 11 // client->host: request a fresh stream (decoder reset)
)

const (
	TCPPort  = 47800
	UDPPort  = 47801
	UIPort   = 47802
	Protocol = 1
)
