# Real-Time E2E Cloud CDC Lakehouse (GCP + Go + Databricks)

[![Live Dashboard](https://img.shields.io/badge/Live-Dashboard-brightgreen?style=for-the-badge)](https://google.com)
![Terraform](https://img.shields.io/badge/Terraform-7B42BC?logo=terraform&logoColor=white&style=for-the-badge)
![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white&style=for-the-badge)
![Databricks](https://img.shields.io/badge/Databricks-FF3621?logo=databricks&logoColor=white&style=for-the-badge)
![GCP](https://img.shields.io/badge/Google_Cloud-4285F4?logo=googlecloud&logoColor=white&style=for-the-badge)

An end-to-end, production-style **Change Data Capture (CDC) & Lakehouse** data engineering pipeline running 24/7 in the cloud at **\$0.00/month** cost. 

It captures row-level database mutations (`INSERT`, `UPDATE`, `DELETE`) directly from PostgreSQL Write-Ahead Logs (WAL) via custom Golang microservices, processes them through a Databricks Delta Lake Medallion architecture, and delivers real-time analytics to a public BI dashboard.

---

##  Live Demo (Zero-Setup Verification)

* **Interactive BI Dashboard:** **[Open Live Looker Studio Report](https://datastudio.google.com/reporting/3590c20a-ec1b-4c0e-8315-dc75928a8195)** *(1-click access, no login required)*
* **End-to-End Pipeline Trigger:** Run `./demo.sh` from this repository to inject live e-commerce transactions into the cloud PostgreSQL instance, trigger the Databricks Medallion job, and watch the BI dashboard update in real time.

---

## Architecture

```mermaid
graph TD
    classDef pg fill:#336791,stroke:#1D3E5E,stroke-width:2px,color:#ffffff,rx:8,ry:8
    classDef golang fill:#00ADD8,stroke:#007D9C,stroke-width:2px,color:#ffffff,rx:8,ry:8
    classDef dbx fill:#FF3621,stroke:#9E1B0E,stroke-width:2px,color:#ffffff,rx:8,ry:8
    classDef gcp fill:#4285F4,stroke:#1A53B0,stroke-width:2px,color:#ffffff,rx:8,ry:8
    classDef bi fill:#34A853,stroke:#1B6E32,stroke-width:2px,color:#ffffff,rx:8,ry:8
    classDef iac fill:#7B42BC,stroke:#4A2375,stroke-width:2px,color:#ffffff,rx:8,ry:8

    TF["Terraform (IaC)<br/>Provisions VPC, VM, GCS, BQ & IAM"]:::iac

    subgraph GCP_VM ["GCP Compute Engine (e2-micro, Always Free)"]
        GEN["Go Order Simulator & Orchestrator<br/>(OLTP Traffic + POST /run-e2e-demo)"]:::golang
        PG[("PostgreSQL 16<br/>(wal_level=logical)")]:::pg
        CDC["Go WAL CDC Consumer<br/>(pglogrepl, ~12 MB RAM)"]:::golang
        SYNC["Reverse ETL Worker<br/>(sync_gold_to_bq.py)"]:::gcp
    end

    subgraph DATABRICKS ["Databricks Free Edition (Serverless)"]
        VOL_IN["Unity Catalog Volume<br/>(cdc_landing/*.jsonl)"]:::dbx
        BRONZE["Bronze Layer<br/>Auto Loader (cloudFiles)"]:::dbx
        SILVER["Silver Layer<br/>Window Dedup + Delta MERGE INTO"]:::dbx
        GOLD["Gold Layer<br/>Business Marts (Funnel & Products)"]:::dbx
        VOL_OUT["Unity Catalog Volume<br/>(gold_export/*.ndjson)"]:::dbx
    end

    BQ[("Google BigQuery<br/>(cdc_gold dataset)")]:::gcp
    LOOKER["Google Looker Studio<br/>(Public Live Dashboard)"]:::bi

    TF -.->|Deploys| GCP_VM
    TF -.->|Provisions| BQ
    GEN ==>|INSERT / UPDATE / DELETE| PG
    PG ==>|Binary WAL Stream| CDC
    CDC ==>|REST API Push| VOL_IN
    VOL_IN ==> BRONZE
    BRONZE ==> SILVER
    SILVER ==> GOLD
    GOLD ==> VOL_OUT
    GEN -.->|Triggers Job & Sync| DATABRICKS
    VOL_OUT ==>|Keyless Workload Identity| SYNC
    SYNC ==>|WRITE_TRUNCATE| BQ
    BQ ==> LOOKER

    linkStyle default stroke:#4B5563,stroke-width:2px
```

---

## Key Engineering Highlights

1. **Ultra-Lightweight Golang CDC (`pglogrepl`):** Instead of running a heavy JVM-based Debezium/Kafka stack that would overwhelm a 1 GB RAM instance, a custom Go consumer streams PostgreSQL's binary logical replication slot directly using ~12 MB of memory, batches mutations into `.jsonl`, and manages `LSN` checkpoints safely.
2. **Serverless Egress Workaround:** Because Databricks Free Edition restricts outbound connections from Serverless Compute, the Go consumer pushes CDC micro-batches via the Databricks Files REST API into a managed **Unity Catalog Volume (`cdc_landing`)**, where **Auto Loader** incrementally ingests them.
3. **Idempotent Medallion Processing:**
   * **Bronze:** Incremental schema-evolving ingestion using `cloudFiles` with `availableNow=True` trigger.
   * **Silver:** Windowed deduplication ordered by `(event_ts, lsn)` followed by an idempotent Delta `MERGE INTO` supporting inserts, status transitions (`created -> paid -> shipped -> cancelled`), and soft deletes.
   * **Gold:** Aggregated analytical marts (`gold_order_funnel` and `gold_product_performance`).
4. **Keyless Reverse ETL & Zero-Trust IAM:** No static JSON service account keys are stored on disk. `sync_gold_to_bq.py` authenticates via **GCE Workload Identity** (`cdc-vm-worker`) to load Gold NDJSON exports into BigQuery.
5. **\$0.00/Month FinOps Design:** Built strictly within **GCP Always Free Tier** (`e2-micro` in `us-central1`, 30 GB standard disk, BigQuery free tier) and **Databricks Free Edition**.

---

## Repository Structure

```text
cdc-lakehouse-go-databricks-gcp/
├── terraform/                  # Infrastructure as Code (GCP VM, Firewall, GCS, BigQuery, IAM)
│   ├── main.tf
│   ├── bigquery.tf
│   ├── iam.tf
│   ├── variables.tf
│   ├── outputs.tf
│   └── startup.sh              # VM bootstrap script (swap, Docker & Compose setup)
├── services/                   # Microservices & Reverse ETL running on GCP VM
│   ├── cdc-consumer/           # Go PostgreSQL WAL logical replication consumer (pglogrepl)
│   ├── generator/              # Go OLTP transaction generator & E2E demo HTTP orchestrator
│   ├── postgres/               # PostgreSQL initialization script (init.sql)
│   ├── sync_gold_to_bq.py      # Keyless Reverse ETL script (Databricks Volume -> BigQuery)
│   └── docker-compose.yml      # Multi-container orchestration
├── Databricks/                 # Databricks Medallion Lakehouse notebooks
│   ├── 01_bronze_ingest.ipynb  # Auto Loader ingestion from Unity Catalog Volume
│   ├── 02_silver_merge.ipynb   # Deduplication & Delta MERGE INTO (SCD1 + Soft Delete)
│   └── 03_gold_marts.ipynb     # Business aggregations & Gold NDJSON export
├── .env.example                # Environment variables template
├── demo.sh                     # One-command E2E verification script for reviewers
└── README.md
```


---

## How to Run & Verify

### Option 1: Instant E2E Verification (No Cloud Setup Required)
You can trigger a live batch of 25 e-commerce events through the already-deployed cloud pipeline:

```bash
chmod +x demo.sh
./demo.sh
```
*Note: Since Databricks Serverless compute spins up on demand, the end-to-end execution takes ~1–3 minutes. Once completed, refresh the [Looker Studio Dashboard](https://datastudio.google.com/reporting/3590c20a-ec1b-4c0e-8315-dc75928a8195) to see the updated metrics.*

### Option 2: Deploy Your Own Infrastructure (Terraform)
If you want to replicate this stack in your own GCP and Databricks accounts:

1. **Provision GCP Infrastructure:**
   ```bash
   cd terraform
   terraform init
   terraform apply -var="project_id=YOUR_GCP_PROJECT_ID"
   ```
2. **Configure Databricks Free Edition:**
   * Create a Unity Catalog schema with two managed volumes: `cdc_landing` and `gold_export`.
   * Import the 3 notebooks from `databricks/` and create a multi-task Workflow (`01_bronze_ingest` → `02_silver_merge` → `03_gold_marts`).
   * Generate a Personal Access Token (PAT).
3. **Start Services on the VM:**
   * SSH into the provisioned `e2-micro` instance, configure `.env` with your `DATABRICKS_HOST`, `DATABRICKS_TOKEN`, and `DATABRICKS_JOB_ID`, and launch the stack:
   ```bash
   docker compose up -d --build
   ```
