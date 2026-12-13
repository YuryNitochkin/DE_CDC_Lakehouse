#!/usr/bin/env bash
set -e

VM_URL="http://34.134.111.182:8080"
DEMO_TOKEN="fb4bd292271704cabd7f0935e1c2ff36"
DASHBOARD_URL="https://datastudio.google.com/reporting/3590c20a-ec1b-4c0e-8315-dc75928a8195"

echo "🚀 Запускаем сквозной E2E CDC-пайплайн..."
echo "1. Генерация 25 транзакций в PostgreSQL"
echo "2. Стриминг WAL через Go CDC Consumer -> Databricks Volumes"
echo "3. Запуск Databricks Medallion Workflow (Bronze -> Silver -> Gold)"
echo "⏳ Ожидаем выполнения (~60-80 сек)..."
echo ""

RESPONSE=$(curl -s -X POST "${VM_URL}/run-e2e-demo" \
  -H "X-Demo-Token: ${DEMO_TOKEN}" \
  --max-time 180)

echo "✅ Ответ пайплайна:"
echo "$RESPONSE"
echo ""
echo "📊 Данные попадут в BigQuery Gold в течение 1 минуты."
echo "🔗 Дашборд: ${DASHBOARD_URL}"
