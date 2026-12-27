ALTER TABLE products
    DROP CONSTRAINT IF EXISTS ck_products_shelf_life,
    DROP COLUMN IF EXISTS shelf_life_date_basis,
    DROP COLUMN IF EXISTS total_shelf_life_days,
    DROP COLUMN IF EXISTS min_days_at_receipt,
    DROP COLUMN IF EXISTS min_days_at_ship;
