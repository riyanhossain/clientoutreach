package fleet

import "database/sql"

// DB gives tests the store's database, for checking the schema itself and for
// rows the store's methods refuse to write.
func DB(s *Store) *sql.DB { return s.db }
