# CommonGear development contract
Read PRODUCT.md, DESIGN.md and docs/STATUS.md before changing behavior.
Implement one reviewable task at a time. Record tested behavior and known gaps.
Never relax tests or database invariants just to make a build green.
All domain access is organization scoped; authorize the actor before opening a tenant transaction.
Never add an AI dependency to booking, authorization or availability decisions.
No real borrower data, secrets or organization claims in fixtures or commits.
Run go test ./..., web typecheck/build and relevant browser/integration tests.
Integration tests require TEST_DATABASE_URL pointing at a disposable database.
A demo is not a production deployment. Do not disable authentication outside loopback demo mode.
