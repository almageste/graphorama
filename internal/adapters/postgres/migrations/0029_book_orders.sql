-- F-44: a book is ordered without a photo; its product tells which book.
ALTER TABLE order_items ALTER COLUMN photo_id DROP NOT NULL;
ALTER TABLE checkout_holds DROP CONSTRAINT checkout_holds_pkey;
ALTER TABLE checkout_holds ALTER COLUMN photo_id DROP NOT NULL;
ALTER TABLE checkout_holds ADD CONSTRAINT checkout_holds_key UNIQUE NULLS NOT DISTINCT (portfolio_id, photo_id, product_id);
