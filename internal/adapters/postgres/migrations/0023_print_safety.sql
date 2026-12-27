-- F-43: a payment made in test mode never prints anything without a confirmation. Stripe names the
-- sessions of its test mode “cs_test_…”.
ALTER TABLE orders ADD COLUMN test boolean NOT NULL DEFAULT false;
UPDATE orders SET test = true WHERE payment_provider = 'stripe' AND payment_ref LIKE 'cs\_test\_%';

-- End of the key an order was sent with: an order unknown to another account is not a cancelled one.
ALTER TABLE print_jobs ADD COLUMN key_hint text NOT NULL DEFAULT '';
UPDATE print_jobs j SET key_hint = a.key_hint FROM print_accounts a
WHERE a.portfolio_id = j.portfolio_id AND a.provider = j.provider;
