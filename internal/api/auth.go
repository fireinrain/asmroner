package api

import (
	"context"
	"strings"
)

const (
	GuestName     = "guest"
	GuestPassword = "guest"
)

func (c *Client) Login(ctx context.Context, name, password string) (LoginResult, error) {
	var result LoginResult
	err := c.PostAnonymous(ctx, "auth/me", map[string]string{"name": name, "password": password}, &result)
	return result, err
}

func (c *Client) LoginGuest(ctx context.Context) (LoginResult, error) {
	return c.Login(ctx, GuestName, GuestPassword)
}

func (c *Client) Me(ctx context.Context) (User, error) {
	var raw struct {
		User            *User  `json:"user"`
		Name            string `json:"name"`
		LoggedIn        bool   `json:"loggedIn"`
		RecommenderUUID string `json:"recommenderUuid"`
	}
	if err := c.Get(ctx, "auth/me", NewParams(), &raw, true); err != nil {
		return User{}, err
	}
	user := User{}
	if raw.User != nil {
		user = *raw.User
	}
	if user.Name == "" {
		user.Name = raw.Name
	}
	user.LoggedIn = raw.LoggedIn || user.LoggedIn
	if user.RecommenderUUID == "" {
		user.RecommenderUUID = raw.RecommenderUUID
	}
	return user, nil
}

func (c *Client) RegistrationStatus(ctx context.Context) (bool, error) {
	var status struct {
		Reg bool `json:"reg"`
	}
	err := c.GetAnonymous(ctx, "auth/reg", NewParams(), &status)
	return status.Reg, err
}

func (c *Client) Register(ctx context.Context, name, password, recommenderUUID string) (LoginResult, error) {
	body := map[string]any{
		"name":     name,
		"password": password,
	}
	if recommenderUUID != "" {
		body["recommenderUuid"] = recommenderUUID
	}
	var result LoginResult
	err := c.PostAnonymous(ctx, "auth/reg", body, &result)
	return result, err
}

func (c *Client) Health(ctx context.Context) (Health, error) {
	body, err := c.GetText(ctx, "health")
	if err != nil {
		return Health{}, err
	}
	return Health{Status: strings.TrimSpace(body)}, nil
}
