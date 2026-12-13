import os
import io
import requests
from google.cloud import bigquery

def load_env(path="/opt/cdc-pipeline/.env"):
    if not os.path.exists(path):
        return
    with open(path) as f:
        for line in f:
            line = line.strip()
            if line and not line.startswith("#") and "=" in line:
                k, v = line.split("=", 1)
                os.environ.setdefault(k.strip(), v.strip())

load_env()

DBX_HOST = os.environ["DATABRICKS_HOST"].rstrip("/")
DBX_TOKEN = os.environ["DATABRICKS_TOKEN"]
PROJECT_ID = "de-cdc-lakehouse"
DATASET_ID = "cdc_gold"

FILES = {
    "gold_order_funnel": "/Volumes/workspace/default/gold_export/gold_order_funnel.jsonl",
    "gold_product_performance": "/Volumes/workspace/default/gold_export/gold_product_performance.jsonl",
}

bq_client = bigquery.Client(project=PROJECT_ID)

for table_name, volume_path in FILES.items():
    url = f"{DBX_HOST}/api/2.0/fs/files{volume_path}"
    resp = requests.get(url, headers={"Authorization": f"Bearer {DBX_TOKEN}"}, timeout=30)
    resp.raise_for_status()

    table_id = f"{PROJECT_ID}.{DATASET_ID}.{table_name}"
    job_config = bigquery.LoadJobConfig(
        source_format=bigquery.SourceFormat.NEWLINE_DELIMITED_JSON,
        autodetect=True,
        write_disposition=bigquery.WriteDisposition.WRITE_TRUNCATE,
    )

    load_job = bq_client.load_table_from_file(
        io.BytesIO(resp.content),
        table_id,
        job_config=job_config,
    )
    load_job.result()
    print(f"[BigQuery] Synced {table_id} ({load_job.output_rows} rows)")
