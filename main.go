package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"math/rand"
	"net/http"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type OrderItemReq struct {
	ProductID string  `json:"productId"`
	Quantity  int     `json:"quantity"`
	Price     float64 `json:"price"`
}

type OrderReq struct {
	CustomerID string         `json:"customerId"`
	Items      []OrderItemReq `json:"items"`
}

type OrderResp struct {
	OrderID     string    `json:"orderId"`
	CustomerID  string    `json:"customerId"`
	TotalAmount float64   `json:"totalAmount"`
	ItemsCount  int       `json:"itemsCount"`
	ProcessedAt time.Time `json:"processedAt"`
}

var db *sql.DB

func main() {
	dbHost := os.Getenv("DB_HOST")
	dbPort := os.Getenv("DB_PORT")
	dbUser := os.Getenv("DB_USER")
	dbPass := os.Getenv("DB_PASSWORD")
	dbName := os.Getenv("DB_NAME")

	if dbHost == "" {
		dbHost = "localhost"
	}
	if dbPort == "" {
		dbPort = "5432"
	}

	dsn := "postgres://" + dbUser + ":" + dbPass + "@" + dbHost + ":" + dbPort + "/" + dbName + "?sslmode=disable"

	var err error
	db, err = sql.Open("pgx", dsn)
	if err != nil {
		log.Fatalf("error opening db: %v", err)
	}
	defer db.Close()

	// 🔁 Intentar conectar varias veces para esperar a Postgres
	for i := 1; i <= 10; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err = db.PingContext(ctx)
		cancel()

		if err == nil {
			log.Println("DB connection OK")
			break
		}

		log.Printf("waiting for db... attempt %d/10: %v", i, err)
		time.Sleep(2 * time.Second)
	}

	if err != nil {
		log.Fatalf("could not connect to db after retries: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/orders", handleCreateOrder)

	log.Println("API running on :5001")
	if err := http.ListenAndServe(":5001", mux); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "only POST allowed", http.StatusMethodNotAllowed)
		return
	}

	var req OrderReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	if len(req.Items) == 0 {
		http.Error(w, "items cannot be empty", http.StatusBadRequest)
		return
	}

	var totalAmount float64
	var itemsCount int
	for _, it := range req.Items {
		totalAmount += float64(it.Quantity) * it.Price
		itemsCount += it.Quantity
	}

	orderID := randomOrderID()

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "tx begin fail", http.StatusInternalServerError)
		return
	}

	_, err = tx.ExecContext(ctx,
		`INSERT INTO orders (order_id, customer_id, total_amount, items_count)
         VALUES ($1, $2, $3, $4)`,
		orderID, req.CustomerID, totalAmount, itemsCount,
	)
	if err != nil {
		tx.Rollback()
		http.Error(w, "insert order fail", http.StatusInternalServerError)
		return
	}

	for _, it := range req.Items {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO order_items (order_id, product_id, quantity, price)
             VALUES ($1, $2, $3, $4)`,
			orderID, it.ProductID, it.Quantity, it.Price,
		)
		if err != nil {
			tx.Rollback()
			http.Error(w, "insert items fail", http.StatusInternalServerError)
			return
		}
	}

	if err := tx.Commit(); err != nil {
		http.Error(w, "commit fail", http.StatusInternalServerError)
		return
	}

	resp := OrderResp{
		OrderID:     orderID,
		CustomerID:  req.CustomerID,
		TotalAmount: totalAmount,
		ItemsCount:  itemsCount,
		ProcessedAt: time.Now().UTC(),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

func randomOrderID() string {
	rand.Seed(time.Now().UnixNano())
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, 6)
	for i := range b {
		b[i] = letters[rand.Intn(len(letters))]
	}
	return "ORD-" + string(b)
}
