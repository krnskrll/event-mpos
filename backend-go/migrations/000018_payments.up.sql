-- Payment at the POS (flow B): which flow and methods a location runs, and one row per payment.
ALTER TABLE public.pos_locations
    ADD COLUMN pay_elsewhere boolean NOT NULL DEFAULT false,
    ADD COLUMN payment_methods text[] NOT NULL DEFAULT '{CASH,CARD_EDC,QRIS_EDC}';
CREATE TABLE public.pos_payments (
    id uuid PRIMARY KEY,
    location_id uuid NOT NULL REFERENCES public.pos_locations(id),
    order_id uuid REFERENCES public.orders(id),
    method varchar(16) NOT NULL,
    status varchar(10) NOT NULL,
    amount bigint NOT NULL,
    cash_received bigint,
    change_amount bigint,
    reference text,
    staff_id uuid,
    created_at timestamptz NOT NULL,
    paid_at timestamptz,
    cancelled_at timestamptz
);
CREATE INDEX idx_pos_payments_order ON public.pos_payments(order_id);
