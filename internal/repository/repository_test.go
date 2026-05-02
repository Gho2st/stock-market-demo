package repository

import (
	"sync"
	"testing"

	"stock-market-demo/internal/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newTestRepo creates a fresh in-memory SQLite repository for each test.

func newTestRepo(t *testing.T) *Repository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared&_busy_timeout=5000"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	require.NoError(t, err)

	repo, err := NewRepository(db)
	require.NoError(t, err)

	// Czyścimy tabele (pamięć współdzielona między testami w pakiecie).
	require.NoError(t, db.Exec("DELETE FROM bank_stocks").Error)
	require.NoError(t, db.Exec("DELETE FROM wallet_stocks").Error)
	require.NoError(t, db.Exec("DELETE FROM log_entries").Error)

	return repo
}

// seedBank is a test helper that sets the bank state before a test runs.
func seedBank(t *testing.T, r *Repository, stocks ...model.BankStock) {
	t.Helper()
	require.NoError(t, r.SetBank(stocks))
}

// SETBANK

func TestSetBank_ReplacesState(t *testing.T) {
	r := newTestRepo(t)

	require.NoError(t, r.SetBank([]model.BankStock{
		{Name: "AAPL", Quantity: 10},
		{Name: "GOOG", Quantity: 5},
	}))

	got, err := r.GetBank()
	require.NoError(t, err)
	assert.Len(t, got, 2)
	// Second call must replace the first state entirely.

	require.NoError(t, r.SetBank([]model.BankStock{
		{Name: "TSLA", Quantity: 3},
	}))

	got, err = r.GetBank()
	require.NoError(t, err)
	assert.Len(t, got, 1)
	assert.Equal(t, "TSLA", got[0].Name)
	assert.Equal(t, 3, got[0].Quantity)
}

// SetBank with an empty list should clear the bank entirely.

func TestSetBank_Empty(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 5})

	require.NoError(t, r.SetBank([]model.BankStock{}))

	got, err := r.GetBank()
	require.NoError(t, err)
	assert.Empty(t, got)
}

// BUY
// A successful buy must decrement the bank, increment the wallet,
// and write exactly one log entry.
func TestBuy_HappyPath(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 10})

	require.NoError(t, r.Buy("wallet1", "AAPL"))

	q, err := r.GetWalletStock("wallet1", "AAPL")
	require.NoError(t, err)
	assert.Equal(t, 1, q)

	bank, err := r.GetBank()
	require.NoError(t, err)
	assert.Equal(t, 9, bank[0].Quantity)

	logs, err := r.GetLog()
	require.NoError(t, err)
	require.Len(t, logs, 1)
	assert.Equal(t, "buy", logs[0].Type)
	assert.Equal(t, "wallet1", logs[0].WalletID)
	assert.Equal(t, "AAPL", logs[0].StockName)
}

// Buying a stock that doesn't exist in the bank must return ErrStockNotFound
// and must not produce a log entry.
func TestBuy_StockDoesNotExist(t *testing.T) {
	r := newTestRepo(t)

	err := r.Buy("wallet1", "TSLA")
	assert.ErrorIs(t, err, ErrStockNotFound)

	logs, _ := r.GetLog()
	assert.Empty(t, logs)
}

// Buying when the bank has quantity 0 must return ErrNoStockInBank
// and must not modify the wallet or the log.
func TestBuy_NoStockInBank(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 0})

	err := r.Buy("wallet1", "AAPL")
	assert.ErrorIs(t, err, ErrNoStockInBank)

	q, _ := r.GetWalletStock("wallet1", "AAPL")
	assert.Equal(t, 0, q)

	logs, _ := r.GetLog()
	assert.Empty(t, logs)
}

// Spec: "if the wallet doesn't exist this operation should create it."
func TestBuy_CreatesWalletImplicitly(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 10})

	require.NoError(t, r.Buy("brand-new-wallet", "AAPL"))

	q, _ := r.GetWalletStock("brand-new-wallet", "AAPL")
	assert.Equal(t, 1, q)
}

// Buying the same stock multiple times must accumulate quantity correctly.
func TestBuy_MultipleSameStock(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 10})

	for i := 0; i < 3; i++ {
		require.NoError(t, r.Buy("wallet1", "AAPL"))
	}

	q, _ := r.GetWalletStock("wallet1", "AAPL")
	assert.Equal(t, 3, q)

	bank, _ := r.GetBank()
	assert.Equal(t, 7, bank[0].Quantity)

	logs, _ := r.GetLog()
	assert.Len(t, logs, 3)
}

// SELL

// A successful sell must decrement the wallet and increment the bank.
func TestSell_HappyPath(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 10})
	require.NoError(t, r.Buy("wallet1", "AAPL"))
	require.NoError(t, r.Buy("wallet1", "AAPL"))

	require.NoError(t, r.Sell("wallet1", "AAPL"))

	q, _ := r.GetWalletStock("wallet1", "AAPL")
	assert.Equal(t, 1, q)

	bank, _ := r.GetBank()
	assert.Equal(t, 9, bank[0].Quantity)
}

// Selling a stock the wallet doesn't own must return ErrNoStockInWallet
// and must not change the bank or the log.
func TestSell_NoStockInWallet(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 10})

	err := r.Sell("wallet1", "AAPL")
	assert.ErrorIs(t, err, ErrNoStockInWallet)

	bank, _ := r.GetBank()
	assert.Equal(t, 10, bank[0].Quantity)

	logs, _ := r.GetLog()
	assert.Empty(t, logs)
}

// Selling the last share must remove the wallet entry entirely
// rather than leaving a row with quantity 0.
func TestSell_LastShareRemovesWalletEntry(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 10})
	require.NoError(t, r.Buy("wallet1", "AAPL"))
	require.NoError(t, r.Sell("wallet1", "AAPL"))

	stocks, _ := r.GetWallet("wallet1")
	assert.Empty(t, stocks)
}

// Regression test: the original Sell implementation had a bug that could
// increment the bank twice. This verifies the increment is exactly +1.

func TestSell_BackToBank(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 10})
	require.NoError(t, r.Buy("wallet1", "AAPL"))

	bankBefore, _ := r.GetBank()
	require.NoError(t, r.Sell("wallet1", "AAPL"))
	bankAfter, _ := r.GetBank()

	assert.Equal(t, bankBefore[0].Quantity+1, bankAfter[0].Quantity,
		"sell should increment bank by exactly 1")
}

// LOG
// The audit log must contain only successful operations, in the order
// they were executed. Failed attempts must not appear.
func TestLog_OnlySuccessfulOperationsInOrder(t *testing.T) {
	r := newTestRepo(t)
	seedBank(t, r,
		model.BankStock{Name: "AAPL", Quantity: 5},
		model.BankStock{Name: "GOOG", Quantity: 5},
	)

	require.NoError(t, r.Buy("wallet1", "AAPL"))
	_ = r.Buy("wallet1", "TSLA")
	_ = r.Sell("wallet1", "GOOG")
	require.NoError(t, r.Buy("wallet2", "GOOG"))
	require.NoError(t, r.Sell("wallet1", "AAPL"))

	logs, err := r.GetLog()
	require.NoError(t, err)
	require.Len(t, logs, 3, "tylko 3 udane operacje powinny być w logu")

	assert.Equal(t, "buy", logs[0].Type)
	assert.Equal(t, "AAPL", logs[0].StockName)

	assert.Equal(t, "buy", logs[1].Type)
	assert.Equal(t, "GOOG", logs[1].StockName)

	assert.Equal(t, "sell", logs[2].Type)
	assert.Equal(t, "AAPL", logs[2].StockName)
}

// CONCURRENCY

func TestBuy_Concurrent_NoOversell(t *testing.T) {
	// TestBuy_Concurrent_NoOversell verifies the core transactional invariants
	// under concurrent load: the bank never goes negative, total stock is
	// conserved across bank and wallet, and the log stays consistent.
	//
	// Note on SQLite: SQLite uses a global write lock (not row-level locking),
	// so under high concurrency many transactions will receive "database is locked"
	// and fail. This is expected — the repository surfaces those as errors and
	// the caller retries or gives up. In production we use Postgres, which has
	// true row-level locking; exactly 10 of 50 goroutines would succeed there.
	//
	// We therefore assert invariants rather than an exact success count.
	r := newTestRepo(t)
	seedBank(t, r, model.BankStock{Name: "AAPL", Quantity: 10})

	const numWorkers = 50
	var wg sync.WaitGroup
	successes := make(chan bool, numWorkers)

	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := r.Buy("wallet-shared", "AAPL")
			successes <- (err == nil)
		}()
	}
	wg.Wait()
	close(successes)

	successCount := 0
	for ok := range successes {
		if ok {
			successCount++
		}
	}

	bank, _ := r.GetBank()
	walletQty, _ := r.GetWalletStock("wallet-shared", "AAPL")
	logs, _ := r.GetLog()

	// Invariant 1: bank never goes negative.
	assert.GreaterOrEqual(t, bank[0].Quantity, 0, "bank must never go negative")

	// Invariant 2: stock is conserved — whatever left the bank is in the wallet.
	assert.Equal(t, 10, bank[0].Quantity+walletQty,
		"bank + wallet should equal initial bank")

	// Invariant 3: one log entry per successful operation, no more.
	assert.Len(t, logs, successCount,
		"log should have exactly one entry per successful buy")

	// Invariant 4: successful buy count equals stock removed from bank.
	assert.Equal(t, 10-bank[0].Quantity, successCount,
		"successful buys should equal stock removed from bank")

	// Sanity: cannot succeed more times than there were shares.
	assert.LessOrEqual(t, successCount, 10, "cannot succeed more than initial stock")
}
