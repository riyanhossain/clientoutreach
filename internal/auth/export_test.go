package auth

import "database/sql"

// DB gives tests the service's database, for checking what is stored.
func DB(s *Service) *sql.DB { return s.db }
