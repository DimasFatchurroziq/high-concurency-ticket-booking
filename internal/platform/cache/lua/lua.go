package lua

import (
	_ "embed"
)

//go:embed stock_decrement.lua
var StockDecrementScript string
