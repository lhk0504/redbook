package jwt

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	Phone string `json:"phone"`
	Uid   string `json:"uid"`
	jwt.RegisteredClaims
}

/*
*
从配置文件中获取密钥
*/
func jwtSecret() []byte {
	secret := os.Getenv("access_secret")
	if secret == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {

			return []byte("fallback-unsafe-key-change-me")
		}
		secret = hex.EncodeToString(b)
		log.Printf("WARNING: JWT_SECRET not set, generated random key. All tokens invalid on restart.")
	}
	return []byte(secret)
}

func createToken(phone, uid string, t time.Time) (string, error) {
	secretKey := jwtSecret()
	// 设置自定义声明和标准声明
	claims := Claims{
		Phone: phone,
		Uid:   uid,
		RegisteredClaims: jwt.RegisteredClaims{
			// 设置过期时间 30 分钟
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(30 * time.Minute)),
			// 签发时间
			IssuedAt: jwt.NewNumericDate(time.Now()),
			// 生效时间
			NotBefore: jwt.NewNumericDate(time.Now()),
			// 签发者
			Issuer: "app",
			// 面向的用户主体（可选）
			Subject: uid,
		},
	}
	// 创建 token 对象，使用 HS256 签名方法
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	// 签名并生成 token 字符串
	tokenString, err := token.SignedString(secretKey)
	if err != nil {
		return "", fmt.Errorf("签名失败: %w", err)
	}
	return tokenString, nil
}

// 解析并验证 JWT token
func parseToken(tokenString string, secretKey []byte) (*Claims, error) {

	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		// 验证签名方法是否匹配
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("非预期的签名方法: %v", token.Header["alg"])
		}
		return secretKey, nil
	})
	if err != nil {
		return nil, fmt.Errorf("token 解析失败: %w", err)
	}
	if claims, ok := token.Claims.(*Claims); ok && token.Valid {
		return claims, nil
	}
	return nil, fmt.Errorf("无效的 token")
}
