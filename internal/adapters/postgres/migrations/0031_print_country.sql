-- F-77: country where the lab said it would print the books of an order, asked before each sending.
ALTER TABLE print_jobs ADD COLUMN country text NOT NULL DEFAULT '';
