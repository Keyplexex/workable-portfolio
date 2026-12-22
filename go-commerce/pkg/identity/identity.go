package identity

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

const (
	timestampShift40 = 40
	timestampShift32 = 32
	timestampShift24 = 24
	timestampShift16 = 16
	timestampShift8  = 8
	versionMask      = 0x0f
	version7         = 0x70
	variantMask      = 0x3f
	variantRFC4122   = 0x80
)

var (
	mu   sync.Mutex
	last [16]byte
)

func New() string {
	mu.Lock()
	defer mu.Unlock()

	var value [16]byte
	_, _ = rand.Read(value[6:])
	milliseconds := uint64(time.Now().UnixMilli())
	value[0] = byte(milliseconds >> timestampShift40)
	value[1] = byte(milliseconds >> timestampShift32)
	value[2] = byte(milliseconds >> timestampShift24)
	value[3] = byte(milliseconds >> timestampShift16)
	value[4] = byte(milliseconds >> timestampShift8)
	value[5] = byte(milliseconds)
	value[6] = value[6]&versionMask | version7
	value[8] = value[8]&variantMask | variantRFC4122

	if bytes.Compare(value[:], last[:]) <= 0 {
		value = last
		increment(&value)
	}
	last = value

	encoded := hex.EncodeToString(value[:])
	return encoded[:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" + encoded[16:20] + "-" + encoded[20:]
}

func increment(value *[16]byte) {
	for i := len(value) - 1; i >= 0; i-- {
		value[i]++
		if value[i] != 0 {
			break
		}
	}
}

func Normalize(value string) string {
	return strings.ToLower(value)
}
