-- 0004_product_stacking.up.sql: stackability and orientation per pack level
-- (ADR 0019). Additive: two nullable columns, both NULL until declared.
ALTER TABLE product_pack_levels
    ADD COLUMN stacking_orientation TEXT CHECK (stacking_orientation IN ('ANY', 'UPRIGHT')),
    ADD COLUMN max_load_on_top_g    BIGINT CHECK (max_load_on_top_g BETWEEN 0 AND 100000000),
    ADD CONSTRAINT ck_product_pack_levels_stacking CHECK (
        num_nonnulls(stacking_orientation, max_load_on_top_g) IN (0, 2)
        AND (stacking_orientation IS NULL OR level IN ('INNER', 'CASE'))
    );
