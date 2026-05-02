package model

// BankStock represents a stock available in the bank (the sole liquidity provider).
// The bank's quantity decreases on buy and increases on sell.
// Name is the primary key — stock names are unique identifiers.
type BankStock struct {
	Name     string `gorm:"primaryKey"`
	Quantity int    `gorm:"not null"`
}

// WalletStock represents how many shares of a given stock a wallet holds.

type WalletStock struct {
	WalletID  string `gorm:"primaryKey;column:wallet_id"`
	StockName string `gorm:"primaryKey;column:stock_name"`
	Quantity  int    `gorm:"not null"`
}

// LogEntry is a single record in the audit log.

type LogEntry struct {
	ID        uint   `gorm:"primaryKey"`
	Type      string `gorm:"not null"` // "buy" or "sell"
	WalletID  string `gorm:"not null"`
	StockName string `gorm:"not null"`
}
