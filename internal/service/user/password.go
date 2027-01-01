package user

import "golang.org/x/crypto/bcrypt"

// Used only to run a normal bcrypt comparison for unknown users (bcrypt.DefaultCost).
const dummyPasswordHash = "$2a$10$P87D7nsU/SrHzC6Vq7.0W.Skw.P6CWWxjVh/tVl4GvAN52MNtGZ0S"

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)

	if err != nil {
		return "", err
	}

	return string(hash), nil
}

func isPasswordCorrect(hash string, password string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}
