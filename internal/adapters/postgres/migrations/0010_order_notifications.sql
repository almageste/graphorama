-- F-41, F-42: sending date of the emails of the order (photographer, buyer). A notification
-- received again by the webhook only sends the missing ones.
ALTER TABLE orders
    ADD COLUMN admin_notified_at    timestamptz,
    ADD COLUMN customer_notified_at timestamptz;

-- Earlier orders (demonstration): nothing to send.
UPDATE orders SET admin_notified_at = created_at, customer_notified_at = created_at;
