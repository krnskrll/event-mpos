-- Promotion for registered emails: who a promotion is for, its uploaded list, and the email on the order.
ALTER TABLE public.promotions ADD COLUMN customers varchar(16) NOT NULL DEFAULT 'ALL';
CREATE TABLE public.pos_promotion_emails (
    promotion_id uuid NOT NULL REFERENCES public.promotions(id) ON DELETE CASCADE,
    email text NOT NULL,
    PRIMARY KEY (promotion_id, email)
);
ALTER TABLE public.orders ADD COLUMN customer_email text;
