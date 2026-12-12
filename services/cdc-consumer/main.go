package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pglogrepl"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
)

type CDCEvent struct {
	EventID    string            `json:"event_id"`
	Op         string            `json:"op"`
	LSN        string            `json:"lsn"`
	EventTS    string            `json:"event_ts"`
	Table      string            `json:"table"`
	BeforeData map[string]string `json:"before,omitempty"`
	AfterData  map[string]string `json:"after,omitempty"`
}

var (
	bufferMu     sync.Mutex
	eventBuffer  []CDCEvent
	lastWriteLSN pglogrepl.LSN
	flushedLSN   pglogrepl.LSN
)

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func decodeTuple(tuple *pglogrepl.TupleData, rel *pglogrepl.RelationMessageV2) map[string]string {
	if tuple == nil || rel == nil {
		return nil
	}
	res := make(map[string]string, len(tuple.Columns))
	for i, col := range tuple.Columns {
		if i >= len(rel.Columns) {
			break
		}
		colName := rel.Columns[i].Name
		switch col.DataType {
		case 'n': // null
			res[colName] = ""
		case 't': // text
			res[colName] = string(col.Data)
		}
	}
	return res
}

func uploadBatchToDatabricks(ctx context.Context, events []CDCEvent, host, token, volumePath string) error {
	if len(events) == 0 {
		return nil
	}

	var buf bytes.Buffer
	for _, ev := range events {
		line, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}

	now := time.Now().UTC()
	fileName := fmt.Sprintf("cdc_%s_%s.jsonl", now.Format("20060102T150405Z"), uuid.New().String()[:8])
	cleanHost := strings.TrimRight(host, "/")
	cleanVol := strings.TrimRight(volumePath, "/")
	apiURL := fmt.Sprintf("%s/api/2.0/fs/files%s/%s?overwrite=true", cleanHost, cleanVol, fileName)

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, apiURL, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/octet-stream")

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("databricks API error (%d): %s", resp.StatusCode, string(body))
	}

	log.Printf("[DATABRICKS] Uploaded %d CDC events -> %s/%s", len(events), cleanVol, fileName)
	return nil
}

func main() {
	ctx := context.Background()

	dbHost := getEnv("DB_HOST", "postgres")
	dbPort := getEnv("DB_PORT", "5432")
	dbUser := getEnv("DB_USER", "cdc_user")
	dbPass := getEnv("DB_PASSWORD", "cdc_pass")
	dbName := getEnv("DB_NAME", "ecommerce")

	dbxHost := os.Getenv("DATABRICKS_HOST")
	dbxToken := os.Getenv("DATABRICKS_TOKEN")
	dbxVolume := getEnv("DATABRICKS_VOLUME_PATH", "/Volumes/workspace/default/cdc_landing")

	if dbxHost == "" || dbxToken == "" {
		log.Fatal("DATABRICKS_HOST and DATABRICKS_TOKEN must be set")
	}

	connString := fmt.Sprintf(
		"postgres://%s:%s@%s:%s/%s?replication=database",
		dbUser, dbPass, dbHost, dbPort, dbName,
	)

	var conn *pgconn.PgConn
	var err error
	for range 15 {
		conn, err = pgconn.Connect(ctx, connString)
		if err == nil {
			break
		}
		log.Println("Waiting for PostgreSQL replication connection...")
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		log.Fatalf("Failed to connect to Postgres: %v", err)
	}
	defer conn.Close(ctx)

	slotName := "cdc_slot"
	pubName := "cdc_pub"

	sysident, err := pglogrepl.IdentifySystem(ctx, conn)
	if err != nil {
		log.Fatalf("IdentifySystem failed: %v", err)
	}
	log.Printf("Connected to Postgres SystemID=%s XLogPos=%s", sysident.SystemID, sysident.XLogPos)

	_, err = pglogrepl.CreateReplicationSlot(ctx, conn, slotName, "pgoutput", pglogrepl.CreateReplicationSlotOptions{
		Temporary: false,
	})
	if err != nil {
		log.Printf("Replication slot note (may already exist): %v", err)
	}

	pluginArgs := []string{
		"proto_version '2'",
		fmt.Sprintf("publication_names '%s'", pubName),
		"messages 'true'",
	}

	err = pglogrepl.StartReplication(ctx, conn, slotName, sysident.XLogPos, pglogrepl.StartReplicationOptions{
		PluginArgs: pluginArgs,
	})
	if err != nil {
		log.Fatalf("StartReplication failed: %v", err)
	}
	log.Println("Logical replication stream started!")

	relations := make(map[uint32]*pglogrepl.RelationMessageV2)
	clientXLogPos := sysident.XLogPos
	standbyDeadline := time.Now().Add(10 * time.Second)

	// Фоновый воркер отправки микро-батчей в Databricks каждые 5 секунд
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		for range ticker.C {
			bufferMu.Lock()
			if len(eventBuffer) == 0 {
				bufferMu.Unlock()
				continue
			}
			batch := make([]CDCEvent, len(eventBuffer))
			copy(batch, eventBuffer)
			targetLSN := lastWriteLSN
			eventBuffer = eventBuffer[:0]
			bufferMu.Unlock()

			if err := uploadBatchToDatabricks(ctx, batch, dbxHost, dbxToken, dbxVolume); err != nil {
				log.Printf("Upload failed (re-queuing %d events): %v", len(batch), err)
				bufferMu.Lock()
				eventBuffer = append(batch, eventBuffer...)
				bufferMu.Unlock()
			} else {
				bufferMu.Lock()
				flushedLSN = targetLSN
				bufferMu.Unlock()
			}
		}
	}()

	for {
		if time.Now().After(standbyDeadline) {
			bufferMu.Lock()
			ackLSN := flushedLSN
			if ackLSN == 0 {
				ackLSN = clientXLogPos
			}
			bufferMu.Unlock()

			err = pglogrepl.SendStandbyStatusUpdate(ctx, conn, pglogrepl.StandbyStatusUpdate{
				WALWritePosition: ackLSN,
				WALFlushPosition: ackLSN,
				WALApplyPosition: ackLSN,
			})
			if err != nil {
				log.Printf("SendStandbyStatusUpdate failed: %v", err)
			}
			standbyDeadline = time.Now().Add(10 * time.Second)
		}

		recvCtx, cancel := context.WithDeadline(ctx, standbyDeadline)
		rawMsg, err := conn.ReceiveMessage(recvCtx)
		cancel()
		if err != nil {
			if pgconn.Timeout(err) {
				continue
			}
			log.Fatalf("ReceiveMessage failed: %v", err)
		}

		if errMsg, ok := rawMsg.(*pgproto3.ErrorResponse); ok {
			log.Fatalf("Postgres WAL error: %+v", errMsg)
		}

		msg, ok := rawMsg.(*pgproto3.CopyData)
		if !ok {
			continue
		}

		switch msg.Data[0] {
		case pglogrepl.PrimaryKeepaliveMessageByteID:
			pkm, err := pglogrepl.ParsePrimaryKeepaliveMessage(msg.Data[1:])
			if err != nil {
				log.Fatalf("ParsePrimaryKeepaliveMessage failed: %v", err)
			}
			if pkm.ReplyRequested {
				standbyDeadline = time.Time{}
			}

		case pglogrepl.XLogDataByteID:
			xld, err := pglogrepl.ParseXLogData(msg.Data[1:])
			if err != nil {
				log.Fatalf("ParseXLogData failed: %v", err)
			}

			logicalMsg, err := pglogrepl.ParseV2(xld.WALData, false)
			if err != nil {
				log.Fatalf("ParseV2 failed: %v", err)
			}

			switch m := logicalMsg.(type) {
			case *pglogrepl.RelationMessageV2:
				relations[m.RelationID] = m

			case *pglogrepl.InsertMessageV2:
				rel := relations[m.RelationID]
				ev := CDCEvent{
					EventID:   uuid.New().String(),
					Op:        "INSERT",
					LSN:       xld.WALStart.String(),
					EventTS:   time.Now().UTC().Format(time.RFC3339Nano),
					Table:     rel.RelationName,
					AfterData: decodeTuple(m.Tuple, rel),
				}
				bufferMu.Lock()
				eventBuffer = append(eventBuffer, ev)
				lastWriteLSN = xld.WALStart
				bufferMu.Unlock()

			case *pglogrepl.UpdateMessageV2:
				rel := relations[m.RelationID]
				ev := CDCEvent{
					EventID:    uuid.New().String(),
					Op:         "UPDATE",
					LSN:        xld.WALStart.String(),
					EventTS:    time.Now().UTC().Format(time.RFC3339Nano),
					Table:      rel.RelationName,
					BeforeData: decodeTuple(m.OldTuple, rel),
					AfterData:  decodeTuple(m.NewTuple, rel),
				}
				bufferMu.Lock()
				eventBuffer = append(eventBuffer, ev)
				lastWriteLSN = xld.WALStart
				bufferMu.Unlock()

			case *pglogrepl.DeleteMessageV2:
				rel := relations[m.RelationID]
				ev := CDCEvent{
					EventID:    uuid.New().String(),
					Op:         "DELETE",
					LSN:        xld.WALStart.String(),
					EventTS:    time.Now().UTC().Format(time.RFC3339Nano),
					Table:      rel.RelationName,
					BeforeData: decodeTuple(m.OldTuple, rel),
				}
				bufferMu.Lock()
				eventBuffer = append(eventBuffer, ev)
				lastWriteLSN = xld.WALStart
				bufferMu.Unlock()
			}

			if xld.WALStart > clientXLogPos {
				clientXLogPos = xld.WALStart
			}
		}
	}
}
