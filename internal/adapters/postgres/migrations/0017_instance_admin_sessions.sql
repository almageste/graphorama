-- F-52: an instance admin signs in to every portfolio, without being a member of each one. A session
-- therefore refers to the account and to the portfolio, no longer to a membership. The right to open
-- the portfolio is checked again at each request.
ALTER TABLE admin_sessions DROP CONSTRAINT admin_sessions_portfolio_id_user_id_fkey;
ALTER TABLE admin_sessions
    ADD FOREIGN KEY (portfolio_id) REFERENCES portfolios (id) ON DELETE CASCADE,
    ADD FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE;
