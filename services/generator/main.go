package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"strings"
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

func triggerDatabricksJob(host, token, jobID string) (int64, error) {
	url := fmt.Sprintf("%s/api/2.1/jobs/run-now", strings.TrimRight(host, "/"))
	payload := fmt.Sprintf(`{"job_id": %s}`, jobID)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewBufferString(payload))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("run-now failed (%d): %s", resp.StatusCode, string(body))
	}

	var res struct {
		RunID int64 `json:"run_id"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return 0, err
	}
	return res.RunID, nil
}

func waitDatabricksRun(host, token string, runID int64) (string, error) {
	url := fmt.Sprintf("%s/api/2.1/jobs/runs/get?run_id=%d", strings.TrimRight(host, "/"), runID)
	client := &http.Client{Timeout: 20 * time.Second}

	for i := 0; i < 36; i++ { // макс 3 минуты ожидания
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			time.Sleep(5 * time.Second)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var state struct {
			State struct {
				LifeCycleState string `json:"life_cycle_state"`
				ResultState    string `json:"result_state"`
			} `json:"state"`
		}
		_ = json.Unmarshal(body, &state)

		if state.State.LifeCycleState == "TERMINATED" || state.State.LifeCycleState == "INTERNAL_ERROR" {
			return state.State.ResultState, nil
		}
		time.Sleep(5 * time.Second)
	}
	return "TIMEOUT", fmt.Errorf("databricks run timed out")
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func runE2EDemoHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("X-Demo-Token") != demoToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	// 1. Генерируем 25 событий в Postgres
	count := 25
	for i := 0; i < count; i++ {
		if i%3 == 0 {
			_ = insertOrder()
		} else {
			_ = updateRandomOrder()
		}
	}

	// 2. Ждем 6 секунд, пока WAL consumer отправит батч в Databricks
	time.Sleep(6 * time.Second)

	// 3. Запускаем Databricks Workflow и ждем завершения
	dbxHost := os.Getenv("DATABRICKS_HOST")
	dbxToken := os.Getenv("DATABRICKS_TOKEN")
	jobID := os.Getenv("DATABRICKS_JOB_ID")

	runID, err := triggerDatabricksJob(dbxHost, dbxToken, jobID)
	if err != nil {
		http.Error(w, fmt.Sprintf("Databricks trigger error: %v", err), http.StatusInternalServerError)
		return
	}

	resultState, err := waitDatabricksRun(dbxHost, dbxToken, runID)
	if err != nil || resultState != "SUCCESS" {
		http.Error(w, fmt.Sprintf("Databricks run failed (%s): %v", resultState, err), http.StatusInternalServerError)
		return
	}

	// 4. Синхронизируем Gold-витрины в BigQuery (если скрипт смонтирован)
	syncStatus := "scheduled_via_cron"
	if _, err := os.Stat("/opt/cdc-pipeline/sync_gold_to_bq.py"); err == nil {
		out, err := exec.Command("python3", "/opt/cdc-pipeline/sync_gold_to_bq.py").CombinedOutput()
		if err != nil {
			syncStatus = fmt.Sprintf("sync_error: %s", string(out))
		} else {
			syncStatus = strings.TrimSpace(string(out))
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"status":            "e2e_pipeline_completed",
		"events_generated":  count,
		"databricks_run_id": runID,
		"databricks_result": resultState,
		"bigquery_sync":     syncStatus,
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

	go func() {
		ticker := time.NewTicker(4 * time.Second)
		for range ticker.C {
			generateSingleEvent()
		}
	}()

	http.HandleFunc("/health", healthHandler)
	http.HandleFunc("/run-e2e-demo", runE2EDemoHandler)

	log.Println("Generator HTTP server listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
