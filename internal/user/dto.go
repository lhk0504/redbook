package user

type CreateUserRequest struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
}
