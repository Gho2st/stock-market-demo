package handler

import (
	"net/http"
	"os"
	"stock-market-demo/internal/model"
	"stock-market-demo/internal/repository"
	"time"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	repo *repository.Repository
}

func NewHandler(repo *repository.Repository) *Handler {
	return &Handler{repo: repo}
}

// BuySell handles POST /wallets/:wallet_id/stocks/:stock_name.
// Buys or sells exactly one share between the bank and the wallet.
func (h *Handler) BuySell(c *gin.Context) {
	walletID := c.Param("wallet_id")
	stockName := c.Param("stock_name")

	if walletID == "" || stockName == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "wallet_id and stock_name are required"})
		return
	}

	var req struct {
		Type string `json:"type" binding:"required,oneof=buy sell"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "type must be 'buy' or 'sell'"})
		return
	}

	var err error
	if req.Type == "buy" {
		err = h.repo.Buy(walletID, stockName)
	} else {
		err = h.repo.Sell(walletID, stockName)
	}

	if err != nil {
		switch err {
		case repository.ErrStockNotFound:
			c.JSON(http.StatusNotFound, gin.H{"error": "stock does not exist"})
		case repository.ErrNoStockInBank, repository.ErrNoStockInWallet:
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		}
		return
	}

	c.Status(http.StatusOK)
}

// GetWallet handles GET /wallets/:wallet_id.
// Returns the wallet's current stock holdings.
// If the wallet doesn't exist yet, returns an empty stocks list.
func (h *Handler) GetWallet(c *gin.Context) {
	walletID := c.Param("wallet_id")

	stocks, err := h.repo.GetWallet(walletID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	type stockResponse struct {
		Name     string `json:"name"`
		Quantity int    `json:"quantity"`
	}

	resp := make([]stockResponse, len(stocks))
	for i, s := range stocks {
		resp[i] = stockResponse{Name: s.StockName, Quantity: s.Quantity}
	}

	c.JSON(http.StatusOK, gin.H{
		"id":     walletID,
		"stocks": resp,
	})
}

// GetWalletStock handles GET /wallets/:wallet_id/stocks/:stock_name.
// Returns a bare integer — the quantity of a single stock in the wallet.
// Returns 0 if the wallet or stock doesn't exist.
func (h *Handler) GetWalletStock(c *gin.Context) {
	walletID := c.Param("wallet_id")
	stockName := c.Param("stock_name")

	quantity, err := h.repo.GetWalletStock(walletID, stockName)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.String(http.StatusOK, "%d", quantity)
}

// GetBank handles GET /stocks.
// Returns the current state of the bank (all available stocks and their quantities).
func (h *Handler) GetBank(c *gin.Context) {
	stocks, err := h.repo.GetBank()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	type bankResp struct {
		Name     string `json:"name"`
		Quantity int    `json:"quantity"`
	}
	resp := make([]bankResp, len(stocks))
	for i, s := range stocks {
		resp[i] = bankResp{Name: s.Name, Quantity: s.Quantity}
	}
	c.JSON(http.StatusOK, gin.H{"stocks": resp})
}

// SetBank handles POST /stocks.
// Replaces the entire bank state with the provided list of stocks.
func (h *Handler) SetBank(c *gin.Context) {
	var req struct {
		Stocks []model.BankStock `json:"stocks" binding:"required,dive"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	for _, s := range req.Stocks {
		if s.Name == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "stock name cannot be empty"})
			return
		}
		if s.Quantity < 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "stock quantity cannot be negative"})
			return
		}
	}

	if err := h.repo.SetBank(req.Stocks); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusOK)
}

// GetLog handles GET /log.
// Returns the full audit log in the order operations occurred.
// Only successful buy/sell operations are logged.
func (h *Handler) GetLog(c *gin.Context) {
	logs, err := h.repo.GetLog()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"log": logs})
}

// Chaos handles POST /chaos.
// Kills only this instance — used to test high availability.
// We respond with 200 first, then wait briefly to let Gin flush the response
// before calling os.Exit. os.Exit is preferable to panic here because it
// bypasses Gin's recovery middleware and guarantees the process actually dies.
func (h *Handler) Chaos(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"message": "this instance is being killed"})
	go func() {
		time.Sleep(100 * time.Millisecond)
		os.Exit(1)
	}()
}
