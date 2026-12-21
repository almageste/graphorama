-- S-06, F-41, F-42: claim on the sending of the order emails. Two simultaneous notifications
-- (retry by Stripe, double click in the admin) only send one email: the first one claims the
-- sending, the others see the claim. A claim older than 5 minutes is taken for an interrupted
-- sending.
ALTER TABLE orders
    ADD COLUMN admin_notify_claimed_at    timestamptz,
    ADD COLUMN customer_notify_claimed_at timestamptz;
