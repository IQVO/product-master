ALTER TABLE product_pack_levels
    DROP CONSTRAINT IF EXISTS ck_product_pack_levels_stacking,
    DROP COLUMN IF EXISTS stacking_orientation,
    DROP COLUMN IF EXISTS max_load_on_top_g;
