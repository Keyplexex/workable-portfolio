package validation

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	MaxPrice      = uint32(1_000_000)
	MaxItemCount  = uint32(1_000)
	MaxStockCount = uint64(1_000_000_000)
	MaxPageSize   = uint32(100)
)

var (
	uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	skuPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
)

func UUID(value string) bool {
	return uuidPattern.MatchString(value)
}

func SKU(value string) bool {
	return skuPattern.MatchString(value)
}

func NormalizeSKU(value string) string {
	return strings.ToUpper(value)
}

func Product(name string, price uint32) bool {
	return len(name) > 0 && len([]rune(name)) <= 200 && price > 0 && price <= MaxPrice
}

func ItemCount(count uint32) bool {
	return count > 0 && count <= MaxItemCount
}

func ChatID(value string) bool {
	parsed, err := strconv.ParseInt(value, 10, 64)
	return err == nil && parsed != 0
}
