-- Permit explicit transaction-local SET ROLE without inheriting domain-table privileges.
GRANT commongear_tenant TO commongear_runtime WITH INHERIT FALSE, SET TRUE;
