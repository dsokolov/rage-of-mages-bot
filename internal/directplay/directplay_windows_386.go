//go:build windows && 386

// Package directplay — COM-обвязка клиента DirectPlay (IDirectPlay4A /
// IDirectPlayLobby3A) через vtable-вызовы 32-битного COM без cgo.
package directplay

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"rom-bot/internal/dpbridge"
)

func debugf(format string, args ...any) {
	if os.Getenv("ROM_DP_DEBUG") != "" {
		fmt.Fprintf(os.Stderr, "rom-dp-bridge: debug: "+format+"\n", args...)
	}
}

// GUID DirectPlay и TCP/IP-провайдера.
var (
	clsidDirectPlay = guid{0xd1eb6d20, 0x8923, 0x11d0, [8]byte{0x9d, 0x97, 0x00, 0xa0, 0xc9, 0x0a, 0x43, 0xcb}}
	iidDirectPlay4A = guid{0x0ab1c531, 0x4745, 0x11d1, [8]byte{0xa7, 0xa1, 0x00, 0x00, 0xf8, 0x03, 0xab, 0xfc}}

	clsidDirectPlayLobby = guid{0x2fe8f810, 0xb2a5, 0x11d0, [8]byte{0xa7, 0x87, 0x00, 0x00, 0xf8, 0x03, 0xab, 0xfc}}
	iidDirectPlayLobby3A = guid{0x2db72491, 0x652c, 0x11d1, [8]byte{0xa7, 0xa8, 0x00, 0x00, 0xf8, 0x03, 0xab, 0xfc}}

	dpspguidTCPIP           = guid{0x36e95ee0, 0x8577, 0x11cf, [8]byte{0x96, 0x0c, 0x00, 0x80, 0xc7, 0x53, 0x4e, 0x82}}
	dpaidServiceProvider    = guid{0x07d916c0, 0xe0af, 0x11cf, [8]byte{0x9c, 0x4e, 0x00, 0xa0, 0xc9, 0x05, 0x42, 0x5e}}
	dpaidINet               = guid{0xc4a54da0, 0xe0af, 0x11cf, [8]byte{0x9c, 0x4e, 0x00, 0xa0, 0xc9, 0x05, 0x42, 0x5e}}
)

const (
	// Смещения методов в vtable (в указателях).
	vtblRelease              = 2
	vtblClose                = 4
	vtblCreatePlayer         = 6
	vtblEnumSessions         = 13
	vtblGetCaps              = 14
	vtblOpen                 = 24
	vtblReceive              = 25
	vtblSend                 = 26
	vtblInitializeConnection = 38
	vtblCreateCompoundAddr   = 14

	clsidContextInprocServer = 1
	coinitApartmentThreaded  = 2

	dpOpenJoin       = 1
	dpSendGuaranteed = 1
	dpidServerPlayer = 1
	dpenumsessionsAvailable = 1

	dperrNoMessages = uint32(0x887700be)

	maxMessageSize = 8 + 0x7e8
)

var (
	modOle32               = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx     = modOle32.NewProc("CoInitializeEx")
	procCoCreateInstance   = modOle32.NewProc("CoCreateInstance")
	procCoUninitialize     = modOle32.NewProc("CoUninitialize")
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// DPSESSIONDESC2 (ANSI), 80 байт на 386.
type sessionDesc2 struct {
	Size             uint32
	Flags            uint32
	GuidInstance     [16]byte
	GuidApplication  [16]byte
	MaxPlayers       uint32
	CurrentPlayers   uint32
	SessionName      uintptr
	Password         uintptr
	Reserved1        uint32
	Reserved2        uint32
	User1            uint32
	User2            uint32
	User3            uint32
	User4            uint32
}

// DPNAME (ANSI), 16 байт на 386.
type dpName struct {
	Size       uint32
	Flags      uint32
	ShortName  uintptr
	LongName   uintptr
}

// DPCAPS, 40 байт на 386.
type dpCaps struct {
	Size          uint32
	Flags         uint32
	MaxBufferSize uint32
	Reserved      [7]uint32
}

// DPCOMPOUNDADDRESSELEMENT, 24 байта на 386.
type compoundAddressElement struct {
	GuidDataType guid
	DataSize     uint32
	Data         uintptr
}

type directPlay struct {
	dp      uintptr
	lobby   uintptr
	playerID uint32
	closed  bool
	comInit bool
}

// Open создаёт COM-объекты DirectPlay и лобби; вызывать на зафиксированном OS-потоке.
func Open() (dpbridge.DirectPlayAPI, error) {
	r1, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	if hr := int32(uint32(r1)); hr < 0 {
		return nil, fmt.Errorf("directplay: CoInitializeEx: HRESULT 0x%08x", uint32(hr))
	}
	debugf("CoInitializeEx ok")
	dp, err := createInstance(&clsidDirectPlay, &iidDirectPlay4A)
	if err != nil {
		coUninitialize()
		return nil, err
	}
	debugf("IDirectPlay4A создан")
	lobby, err := createInstance(&clsidDirectPlayLobby, &iidDirectPlayLobby3A)
	if err != nil {
		comCall(dp, vtblRelease)
		coUninitialize()
		return nil, err
	}
	debugf("IDirectPlayLobby3A создан")
	return &directPlay{dp: dp, lobby: lobby, comInit: true}, nil
}

func coUninitialize() {
	procCoUninitialize.Call()
}

func createInstance(rclsid, riid *guid) (uintptr, error) {
	var obj uintptr
	r1, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(rclsid)),
		0,
		clsidContextInprocServer,
		uintptr(unsafe.Pointer(riid)),
		uintptr(unsafe.Pointer(&obj)),
	)
	if hr := hrOf(r1); hr < 0 {
		return 0, fmt.Errorf("directplay: CoCreateInstance: HRESULT 0x%08x", uint32(hr))
	}
	return obj, nil
}

func hrOf(r uintptr) int32 { return int32(uint32(r)) }

func comCall(this uintptr, index int, args ...uintptr) int32 {
	vtbl := *(*uintptr)(unsafe.Pointer(this))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(index)*4))
	all := make([]uintptr, 0, len(args)+1)
	all = append(all, this)
	all = append(all, args...)
	r1, _, _ := syscall.SyscallN(fn, all...)
	return hrOf(r1)
}

func hrError(op string, hr int32) error {
	return fmt.Errorf("directplay: %s: HRESULT 0x%08x", op, uint32(hr))
}

// InitializeConnection создаёт адрес TCP/IP-провайдера и инициализирует соединение.
func (d *directPlay) InitializeConnection(host string) error {
	hostBytes, err := ansiBytes(host, true)
	if err != nil {
		return fmt.Errorf("directplay: хост %q: %w", host, err)
	}
	elems := [2]compoundAddressElement{
		{GuidDataType: dpaidServiceProvider, DataSize: uint32(unsafe.Sizeof(dpspguidTCPIP)), Data: uintptr(unsafe.Pointer(&dpspguidTCPIP))},
		{GuidDataType: dpaidINet, DataSize: uint32(len(hostBytes)), Data: uintptr(unsafe.Pointer(&hostBytes[0]))},
	}
	var addr [256]byte
	size := uint32(len(addr))
	hr := comCall(d.lobby, vtblCreateCompoundAddr,
		uintptr(unsafe.Pointer(&elems[0])),
		2,
		uintptr(unsafe.Pointer(&addr[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	debugf("CreateCompoundAddress hr=0x%08x size=%d", uint32(hr), size)
	if hr < 0 {
		return hrError("CreateCompoundAddress", hr)
	}
	debugf("вызов InitializeConnection")
	hr = comCall(d.dp, vtblInitializeConnection, uintptr(unsafe.Pointer(&addr[0])), 0)
	debugf("InitializeConnection hr=0x%08x", uint32(hr))
	if hr < 0 {
		return hrError("InitializeConnection", hr)
	}
	return nil
}

var enumState struct {
	mu       sync.Mutex
	sessions []dpbridge.SessionInfo
}

var enumCallback = syscall.NewCallback(enumSessionsProc)

func enumSessionsProc(sdPtr, _, flags, _ uintptr) uintptr {
	// NULL вместо описания сессии — таймаут перечисления; FALSE останавливает цикл.
	if sdPtr == 0 {
		return 0
	}
	guid := *(*[16]byte)(unsafe.Pointer(sdPtr + 8))
	namePtr := *(*uintptr)(unsafe.Pointer(sdPtr + 48))
	name := ""
	if namePtr != 0 {
		name = cp1251ToString(cString(namePtr))
	}
	enumState.mu.Lock()
	enumState.sessions = append(enumState.sessions, dpbridge.SessionInfo{Name: name, Instance: guid})
	enumState.mu.Unlock()
	return 1
}

// EnumSessions перечисляет доступные сессии по TCP/IP-провайдеру.
func (d *directPlay) EnumSessions() ([]dpbridge.SessionInfo, error) {
	enumState.mu.Lock()
	enumState.sessions = nil
	enumState.mu.Unlock()

	var sd sessionDesc2
	sd.Size = uint32(unsafe.Sizeof(sd))
	debugf("вызов EnumSessions")
	hr := comCall(d.dp, vtblEnumSessions,
		uintptr(unsafe.Pointer(&sd)),
		1000,
		enumCallback,
		0,
		dpenumsessionsAvailable,
	)
	debugf("EnumSessions hr=0x%08x sessions=%d", uint32(hr), len(enumState.sessions))
	if hr < 0 {
		return nil, hrError("EnumSessions", hr)
	}
	enumState.mu.Lock()
	out := make([]dpbridge.SessionInfo, len(enumState.sessions))
	copy(out, enumState.sessions)
	enumState.mu.Unlock()
	return out, nil
}

// Open входит в сессию (DPOPEN_JOIN).
func (d *directPlay) Open(s dpbridge.SessionInfo) error {
	var sd sessionDesc2
	sd.Size = uint32(unsafe.Sizeof(sd))
	copy(sd.GuidInstance[:], s.Instance[:])
	debugf("вызов Open %q", s.Name)
	hr := comCall(d.dp, vtblOpen, uintptr(unsafe.Pointer(&sd)), dpOpenJoin)
	debugf("Open hr=0x%08x", uint32(hr))
	if hr < 0 {
		return hrError("Open", hr)
	}
	return nil
}

// CreatePlayer создаёт локального игрока с указанным именем.
func (d *directPlay) CreatePlayer(name string) error {
	raw, err := ansiBytes(name, true)
	if err != nil {
		return fmt.Errorf("directplay: имя игрока %q: %w", name, err)
	}
	var dn dpName
	dn.Size = uint32(unsafe.Sizeof(dn))
	ptr := uintptr(unsafe.Pointer(&raw[0]))
	dn.ShortName = ptr
	dn.LongName = ptr
	var id uint32
	hr := comCall(d.dp, vtblCreatePlayer,
		uintptr(unsafe.Pointer(&id)),
		uintptr(unsafe.Pointer(&dn)),
		0,
		0,
		0,
		0,
	)
	debugf("CreatePlayer hr=0x%08x id=%d", uint32(hr), id)
	if hr < 0 {
		return hrError("CreatePlayer", hr)
	}
	d.playerID = id
	return nil
}

// Caps возвращает флаги возможностей провайдера.
func (d *directPlay) Caps() (uint32, error) {
	var caps dpCaps
	caps.Size = uint32(unsafe.Sizeof(caps))
	hr := comCall(d.dp, vtblGetCaps, uintptr(unsafe.Pointer(&caps)), 0)
	debugf("GetCaps hr=0x%08x flags=0x%08x", uint32(hr), caps.Flags)
	if hr < 0 {
		return 0, hrError("GetCaps", hr)
	}
	return caps.Flags, nil
}

// Send отправляет гарантированное сообщение серверному игроку.
func (d *directPlay) Send(data []byte) error {
	if d.playerID == 0 {
		return errors.New("directplay: игрок не создан")
	}
	if len(data) == 0 {
		return errors.New("directplay: пустое сообщение")
	}
	if len(data) > maxMessageSize {
		return fmt.Errorf("directplay: сообщение %d байт длиннее %d", len(data), maxMessageSize)
	}
	hr := comCall(d.dp, vtblSend,
		uintptr(d.playerID),
		dpidServerPlayer,
		dpSendGuaranteed,
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)),
	)
	if hr < 0 {
		return hrError("Send", hr)
	}
	return nil
}

// Receive читает одно сообщение или возвращает nil,nil по истечении timeout.
func (d *directPlay) Receive(timeout time.Duration) ([]byte, error) {
	deadline := time.Now().Add(timeout)
	buf := make([]byte, maxMessageSize)
	for {
		var from, to uint32
		size := uint32(len(buf))
		hr := comCall(d.dp, vtblReceive,
			uintptr(unsafe.Pointer(&from)),
			uintptr(unsafe.Pointer(&to)),
			0,
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
		)
		if hr >= 0 {
			if size > uint32(len(buf)) {
				size = uint32(len(buf))
			}
			out := make([]byte, size)
			copy(out, buf[:size])
			return out, nil
		}
		if uint32(hr) != dperrNoMessages {
			return nil, hrError("Receive", hr)
		}
		now := time.Now()
		if !now.Before(deadline) {
			return nil, nil
		}
		pause := 2 * time.Millisecond
		if rem := deadline.Sub(now); rem < pause {
			pause = rem
		}
		time.Sleep(pause)
	}
}

// Close закрывает соединение и освобождает COM-объекты.
func (d *directPlay) Close() error {
	if d.closed {
		return nil
	}
	d.closed = true
	if d.dp != 0 {
		comCall(d.dp, vtblClose)
		comCall(d.dp, vtblRelease)
		d.dp = 0
	}
	if d.lobby != 0 {
		comCall(d.lobby, vtblRelease)
		d.lobby = 0
	}
	if d.comInit {
		coUninitialize()
		d.comInit = false
	}
	return nil
}

func cString(ptr uintptr) []byte {
	if ptr == 0 {
		return nil
	}
	var out []byte
	for i := uintptr(0); i < 4096; i++ {
		c := *(*byte)(unsafe.Pointer(ptr + i))
		if c == 0 {
			break
		}
		out = append(out, c)
	}
	return out
}

var cp1251High = [128]rune{
	0x0402, 0x0403, 0x201A, 0x0453, 0x201E, 0x2026, 0x2020, 0x2021,
	0x20AC, 0x2030, 0x0409, 0x2039, 0x040A, 0x040C, 0x040B, 0x040F,
	0x0452, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x0000, 0x2122, 0x0459, 0x203A, 0x045A, 0x045C, 0x045B, 0x045F,
	0x00A0, 0x040E, 0x045E, 0x0408, 0x00A4, 0x0490, 0x00A6, 0x00A7,
	0x0401, 0x00A9, 0x0404, 0x00AB, 0x00AC, 0x00AD, 0x00AE, 0x0407,
	0x00B0, 0x00B1, 0x0406, 0x0456, 0x0491, 0x00B5, 0x00B6, 0x00B7,
	0x0451, 0x2116, 0x0454, 0x00BB, 0x0458, 0x0405, 0x0455, 0x0457,
	0x0410, 0x0411, 0x0412, 0x0413, 0x0414, 0x0415, 0x0416, 0x0417,
	0x0418, 0x0419, 0x041A, 0x041B, 0x041C, 0x041D, 0x041E, 0x041F,
	0x0420, 0x0421, 0x0422, 0x0423, 0x0424, 0x0425, 0x0426, 0x0427,
	0x0428, 0x0429, 0x042A, 0x042B, 0x042C, 0x042D, 0x042E, 0x042F,
	0x0430, 0x0431, 0x0432, 0x0433, 0x0434, 0x0435, 0x0436, 0x0437,
	0x0438, 0x0439, 0x043A, 0x043B, 0x043C, 0x043D, 0x043E, 0x043F,
	0x0440, 0x0441, 0x0442, 0x0443, 0x0444, 0x0445, 0x0446, 0x0447,
	0x0448, 0x0449, 0x044A, 0x044B, 0x044C, 0x044D, 0x044E, 0x044F,
}

var cp1251Encode = func() map[rune]byte {
	m := make(map[rune]byte, 128)
	for i, r := range cp1251High {
		if r != 0 {
			m[r] = byte(i + 0x80)
		}
	}
	return m
}()

func cp1251ToString(b []byte) string {
	var sb strings.Builder
	for _, c := range b {
		if c < 0x80 {
			sb.WriteByte(c)
		} else {
			sb.WriteRune(cp1251High[c-0x80])
		}
	}
	return sb.String()
}

func ansiBytes(s string, nul bool) ([]byte, error) {
	out := make([]byte, 0, len(s)+1)
	for _, r := range s {
		if r < 0x80 {
			out = append(out, byte(r))
			continue
		}
		c, ok := cp1251Encode[r]
		if !ok {
			return nil, fmt.Errorf("символ %q (U+%04X) невыразим в cp1251", r, r)
		}
		out = append(out, c)
	}
	if nul {
		out = append(out, 0)
	}
	return out, nil
}
