-- 1. Создаем таблицу заказов
CREATE TABLE IF NOT EXISTS orders (
    order_id SERIAL PRIMARY KEY,
    customer_id INT NOT NULL,
    product_name VARCHAR(100) NOT NULL,
    status VARCHAR(20) NOT NULL,
    amount NUMERIC(10, 2) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. Включаем полную запись старых/новых строк в WAL для UPDATE и DELETE
ALTER TABLE orders REPLICA IDENTITY FULL;

-- 3. Создаем публикацию для логической репликации
CREATE PUBLICATION cdc_pub FOR TABLE orders;
