DROP TABLE public.pos_store_doku;
DROP INDEX public.idx_pos_payments_open;
ALTER TABLE public.pos_payments DROP COLUMN provider_ref, DROP COLUMN qr_content, DROP COLUMN expires_at,
    DROP COLUMN cart, DROP COLUMN issuer, DROP COLUMN checked_at;
