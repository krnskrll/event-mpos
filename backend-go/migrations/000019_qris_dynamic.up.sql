-- QRIS Dinamis (DOKU): the QR on a payment row, and each store's DOKU sub-merchant status.
ALTER TABLE public.pos_payments
    ADD COLUMN provider_ref text UNIQUE,
    ADD COLUMN qr_content text,
    ADD COLUMN expires_at timestamptz,
    ADD COLUMN cart jsonb,
    ADD COLUMN issuer text,
    ADD COLUMN checked_at timestamptz;
CREATE INDEX idx_pos_payments_open ON public.pos_payments(status, expires_at);
CREATE TABLE public.pos_store_doku (
    store_id uuid PRIMARY KEY REFERENCES public.pos_stores(id),
    status varchar(10) NOT NULL,
    note text,
    merchant_id text,
    postal_code varchar(5),
    whatsapp text,
    updated_at timestamptz NOT NULL
);
