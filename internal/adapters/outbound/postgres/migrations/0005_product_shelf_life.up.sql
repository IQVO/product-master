-- 0005_product_shelf_life.up.sql: the shelf-life rule of a product (ADR 0020).
-- Additive: four nullable columns. A NULL basis means "never declared", which
-- is not the same as a declared 'NONE'.
ALTER TABLE products
    ADD COLUMN shelf_life_date_basis TEXT    CHECK (shelf_life_date_basis IN ('EXPIRY', 'BEST_BEFORE', 'NONE')),
    ADD COLUMN total_shelf_life_days INTEGER CHECK (total_shelf_life_days BETWEEN 1 AND 36500),
    ADD COLUMN min_days_at_receipt   INTEGER CHECK (min_days_at_receipt BETWEEN 0 AND 36500),
    ADD COLUMN min_days_at_ship      INTEGER CHECK (min_days_at_ship BETWEEN 0 AND 36500),
    ADD CONSTRAINT ck_products_shelf_life CHECK (
        num_nonnulls(shelf_life_date_basis, min_days_at_receipt, min_days_at_ship) IN (0, 3)
        AND (total_shelf_life_days IS NULL OR shelf_life_date_basis IS NOT NULL)
        AND min_days_at_ship <= min_days_at_receipt
        AND min_days_at_receipt <= COALESCE(total_shelf_life_days, 36500)
        AND (shelf_life_date_basis <> 'NONE' OR (total_shelf_life_days IS NULL AND min_days_at_receipt = 0))
    );
