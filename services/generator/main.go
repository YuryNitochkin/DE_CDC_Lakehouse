package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"time"

	_ "github.com/lib/pq"
)

var (
	db        *sql.DB
	demoToken string
	products  = []struct {
		Name  string
		Price float64
	}{
		{"Mechanical Keyboard", 129.99},
		{"Wireless Mouse", 59.50},
		{"27-inch 4K Monitor", 349.00},
		{"USB-C Docking Station", 89.90},
		{"Noise Cancelling Headphones", 249.00},
		{"Webcam 1080p", 69.99},
		{"Ergonomic Laptop Stand", 45.00},
	}
)

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func insertOrder() error {
	p := products[rand.Intn(len(products))]
	customerID := 1000 + rand.Intn(50)
	_, err := db.Exec(
		`INSERT INTO orders (customer_id, product_name, status, amount) VALUES ($1, $2, 'created', $3)`,
		customerID, p.Name, p.Price,
	)
	if err == nil {
		log.Printf("[INSERT] customer=%d product=%q amount=%.2f", customerID, p.Name, p.Price)
	}
	return err
}

func updateRandomOrder() error {
	var orderID int
	var status string
	err := db.QueryRow(
		`SELECT order_id, status FROM orders WHERE status IN ('created', 'paid') ORDER BY RANDOM() LIMIT 1`,
	).Scan(&orderID, &status)
	if err == sql.ErrNoRows {
		return insertOrder()
	}
	if err != nil {
		return err
	}

	nextStatus := "paid"
	if status == "paid" {
		if rand.Float64() < 0.8 {
			nextStatus = "shipped"
		} else {
			nextStatus = "cancelled"
		}
	} else if rand.Float64() < 0.2 {
		nextStatus = "cancelled"
	}

	_, err = db.Exec(
		`UPDATE orders SET status = $1, updated_at = NOW() WHERE order_id = $2`,
		nextStatus, orderID,
	)
	if err == nil {
		log.Printf("[UPDATE] order_id=%d: %s -> %s", orderID, status, nextStatus)
	}
	return err
}

func deleteCancelledOrder() error {
	var orderID int
	err := db.QueryRow(
		`SELECT order_id FROM orders WHERE status = 'cancelled' ORDER BY RANDOM() LIMIT 1`,
	).Scan(&orderID)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}

	_, err = db.Exec(`DELETE FROM orders WHERE order_id = $1`, orderID)
	if err == nil {
		log.Printf("[DELETE] order_id=%d", orderID)
	}
	return err
}

func generateSingleEvent() {
	r := rand.Float64()
	var err error
	switch {
	case r < 0.55:
		err = insertOrder()
	case r < 0.90:
		err = updateRandomOrder()
	default:
		err = deleteCancelledOrder()
	}
	if err != nil {
		log.Printf("error generating event: %v", err)
	}
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func triggerBatchHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("X-Demo-Token") != demoToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	count := 25
	for i := 0; i < count; i++ {
		if i%3 == 0 {
			_ = insertOrder()
		} else {
			_ = updateRandomOrder()
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":           "batch_generated",
		"events_triggered": count,
	})
}

func main() {
	dsn := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		getEnv("DB_HOST", "postgres"),
		getEnv("DB_PORT", "5432"),
		getEnv("DB_USER", "cdc_user"),
		getEnv("DB_PASSWORD", "cdc_pass"),
		getEnv("DB_NAME", "ecommerce"),
	)
	demoToken = getEnv("DEMO_TOKEN", "local-dev-token")

	var err error
	for i := 0; i < 15; i++ {
		db, err = sql.Open("postgres", dsn)
		if err == nil && db.Ping() == nil {
			break
		}
		log.Println("Waiting for PostgreSQL...")
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		log.Fatalf("Could not connect to database: %v", err)
	}
	defer db.Close()

	// Стартовая пачка из 10 заказов при запуске
	for i := 0; i < 10; i++ {
		_ = insertOrder()
	}

	// Фоновая генерация каждые 4 секунды
	go func() {
		ticker := time.NewTicker(4 * time.Second)
		for range ticker.C {
			generateSingleEvent()
		}
	}()

	http.HandleFunc("/health", healthHandler)
	http.HandleFunc("/trigger-batch", triggerBatchHandler)

	log.Println("Generator HTTP server listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
