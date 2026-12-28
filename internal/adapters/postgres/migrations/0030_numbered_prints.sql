-- F-33, F-70: a size sold only in limited editions is a product type of its own. A new type rather
-- than ADD VALUE, whose value could not be used in the same transaction.
ALTER TYPE product_kind RENAME TO product_kind_old;
CREATE TYPE product_kind AS ENUM ('print', 'numbered_print', 'object', 'book');
ALTER TABLE products ALTER COLUMN kind TYPE product_kind USING kind::text::product_kind;
DROP TYPE product_kind_old;

-- The sizes already limited on a photo.
UPDATE products p SET kind = 'numbered_print'
    WHERE EXISTS (SELECT 1 FROM editions e WHERE e.portfolio_id = p.portfolio_id AND e.product_id = p.id);
