package repository

import (
	"errors"
	"fmt"
	"stock-market-demo/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrStockNotFound   = errors.New("stock does not exist")
	ErrNoStockInBank   = errors.New("no stock available in bank")
	ErrNoStockInWallet = errors.New("no stock in wallet")
)

type Repository struct {
	db *gorm.DB
}

// NewRepository runs AutoMigrate to create or update tables, then returns
// a ready-to-use repository. AutoMigrate is idempotent — safe to call on
// every startup even when tables already exist.
func NewRepository(db *gorm.DB) (*Repository, error) {
	if err := db.AutoMigrate(&model.BankStock{}, &model.WalletStock{}, &model.LogEntry{}); err != nil {
		return nil, fmt.Errorf("auto-migrate: %w", err)
	}
	return &Repository{db: db}, nil
}

// Buy transfers exactly one share of stockName from the bank to the wallet.
//
// Lock order: BANK → WALLET. This order is maintained in Sell as well.
// Consistent lock ordering across all transactions prevents deadlocks when
// two goroutines execute Buy and Sell concurrently.
func (r *Repository) Buy(walletID, stockName string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var bank model.BankStock
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bank, "name = ?", stockName).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrStockNotFound
			}
			return fmt.Errorf("lock bank: %w", err)
		}

		if bank.Quantity < 1 {
			return ErrNoStockInBank
		}

		bank.Quantity--
		if err := tx.Save(&bank).Error; err != nil {
			return fmt.Errorf("save bank: %w", err)
		}

		var ws model.WalletStock
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ws, "wallet_id = ? AND stock_name = ?", walletID, stockName).Error

		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			ws = model.WalletStock{
				WalletID:  walletID,
				StockName: stockName,
				Quantity:  1,
			}
			if err := tx.Create(&ws).Error; err != nil {
				return fmt.Errorf("create wallet stock: %w", err)
			}
		case err != nil:
			return fmt.Errorf("lock wallet stock: %w", err)
		default:
			ws.Quantity++
			if err := tx.Save(&ws).Error; err != nil {
				return fmt.Errorf("save wallet stock: %w", err)
			}
		}

		if err := tx.Create(&model.LogEntry{
			Type:      "buy",
			WalletID:  walletID,
			StockName: stockName,
		}).Error; err != nil {
			return fmt.Errorf("write log: %w", err)
		}
		return nil
	})
}

// Sell transfers exactly one share of stockName from the wallet back to the bank.
//
// Lock order: BANK → WALLET, same as Buy, to prevent deadlocks.
// We lock the bank first even though we validate the wallet first —
// the lock order matters more than the validation order.
func (r *Repository) Sell(walletID, stockName string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		// Lock the bank row if it exists. A missing bank row is not an error
		// here — selling a stock that was never set up in the bank is allowed;
		// we create the bank row at the end in that case.
		var bank model.BankStock
		bankExists := true
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&bank, "name = ?", stockName).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				bankExists = false
			} else {
				return fmt.Errorf("lock bank: %w", err)
			}
		}

		var ws model.WalletStock
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&ws, "wallet_id = ? AND stock_name = ?", walletID, stockName).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNoStockInWallet
			}
			return fmt.Errorf("lock wallet stock: %w", err)
		}

		if ws.Quantity < 1 {
			return ErrNoStockInWallet
		}

		ws.Quantity--
		if ws.Quantity == 0 {
			if err := tx.Delete(&ws).Error; err != nil {
				return fmt.Errorf("delete wallet stock: %w", err)
			}
		} else {
			if err := tx.Save(&ws).Error; err != nil {
				return fmt.Errorf("save wallet stock: %w", err)
			}
		}

		if bankExists {
			bank.Quantity++
			if err := tx.Save(&bank).Error; err != nil {
				return fmt.Errorf("save bank: %w", err)
			}
		} else {
			bank = model.BankStock{Name: stockName, Quantity: 1}
			if err := tx.Create(&bank).Error; err != nil {
				return fmt.Errorf("create bank: %w", err)
			}
		}

		if err := tx.Create(&model.LogEntry{
			Type:      "sell",
			WalletID:  walletID,
			StockName: stockName,
		}).Error; err != nil {
			return fmt.Errorf("write log: %w", err)
		}
		return nil
	})
}

// GetWallet returns all stock holdings for the given wallet.
// Returns an empty slice if the wallet has never been used.
func (r *Repository) GetWallet(walletID string) ([]model.WalletStock, error) {
	var stocks []model.WalletStock
	err := r.db.Where("wallet_id = ?", walletID).Find(&stocks).Error
	return stocks, err
}

// GetWalletStock returns the quantity of a single stock in a wallet.
// Returns 0 without an error if the wallet or stock doesn't exist.
func (r *Repository) GetWalletStock(walletID, stockName string) (int, error) {
	var ws model.WalletStock
	err := r.db.Where("wallet_id = ? AND stock_name = ?", walletID, stockName).First(&ws).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	return ws.Quantity, nil
}

// GetBank returns all stocks in the bank, ordered alphabetically by name.

func (r *Repository) GetBank() ([]model.BankStock, error) {
	var stocks []model.BankStock
	err := r.db.Order("name ASC").Find(&stocks).Error
	return stocks, err
}

// SetBank replaces the entire bank state in a single transaction.
// Either the full new state is applied or nothing changes.
// WHERE 1=1 is required by GORM when deleting without a specific condition —
// it's a safety guard GORM added to prevent accidental full-table deletes.
func (r *Repository) SetBank(stocks []model.BankStock) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("1 = 1").Delete(&model.BankStock{}).Error; err != nil {
			return fmt.Errorf("clear bank: %w", err)
		}
		if len(stocks) == 0 {
			return nil
		}
		if err := tx.CreateInBatches(stocks, 100).Error; err != nil {
			return fmt.Errorf("insert bank stocks: %w", err)
		}
		return nil
	})
}

// GetLog returns all audit log entries in the order they were created.

func (r *Repository) GetLog() ([]model.LogEntry, error) {
	var logs []model.LogEntry
	err := r.db.Order("id ASC").Find(&logs).Error
	return logs, err
}
