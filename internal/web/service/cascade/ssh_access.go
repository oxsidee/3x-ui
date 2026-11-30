package cascade

import (
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/util/netsafe"
)

const (
	AuthPassword = "password"
	AuthKey      = "key"

	secretFieldSecret       = "secret"
	secretFieldPassphrase   = "passphrase"
	secretFieldSudoPassword = "sudoPassword"
)

type SshAccessInput struct {
	Name              string `json:"name" form:"name"`
	Host              string `json:"host" form:"host"`
	Port              int    `json:"port" form:"port"`
	Username          string `json:"username" form:"username"`
	AuthType          string `json:"authType" form:"authType"`
	Secret            string `json:"secret" form:"secret"`
	Passphrase        string `json:"passphrase" form:"passphrase"`
	SudoPassword      string `json:"sudoPassword" form:"sudoPassword"`
	ClearSudoPassword bool   `json:"clearSudoPassword" form:"clearSudoPassword"`
}

type SshAccessService struct{}

func (s *SshAccessService) List() ([]*model.SshAccess, error) {
	rows := []*model.SshAccess{}
	err := database.GetDB().Order("name asc").Find(&rows).Error
	return rows, err
}

func (s *SshAccessService) Get(id int) (*model.SshAccess, error) {
	var row model.SshAccess
	if err := database.GetDB().First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, common.NewError("SSH access not found")
		}
		return nil, err
	}
	return &row, nil
}

func (in *SshAccessInput) normalize() error {
	in.Name = strings.TrimSpace(in.Name)
	in.Host = strings.TrimSpace(in.Host)
	in.Username = strings.TrimSpace(in.Username)
	if in.Name == "" {
		return common.NewError("SSH access name is required")
	}
	if in.Username == "" {
		return common.NewError("SSH user name is required")
	}
	if in.Host != "" {
		host, err := netsafe.NormalizeHost(in.Host)
		if err != nil {
			return common.NewError(err.Error())
		}
		in.Host = host
	}
	if in.Port == 0 {
		in.Port = 22
	}
	if in.Port < 1 || in.Port > 65535 {
		return common.NewError("SSH port must be 1-65535")
	}
	if strings.ContainsAny(in.SudoPassword, "\r\n\x00") {
		return common.NewError("sudo password must be a single line")
	}
	if in.ClearSudoPassword && in.SudoPassword != "" {
		return common.NewError("choose whether to replace or clear the sudo password")
	}
	if in.AuthType != AuthKey {
		in.AuthType = AuthPassword
	}
	if in.AuthType == AuthPassword {
		in.Passphrase = ""
	}
	return nil
}

func checkPrivateKey(key, passphrase string) error {
	var err error
	if passphrase == "" {
		_, err = ssh.ParsePrivateKey([]byte(key))
	} else {
		_, err = ssh.ParsePrivateKeyWithPassphrase([]byte(key), []byte(passphrase))
	}
	if err != nil {
		return common.NewError("cannot read the private key: " + err.Error())
	}
	return nil
}

func normalizeKeyText(key string) string {
	key = strings.TrimSpace(strings.ReplaceAll(key, "\r\n", "\n"))
	if key == "" {
		return ""
	}
	return key + "\n"
}

func (s *SshAccessService) apply(row *model.SshAccess, in *SshAccessInput) error {
	if in.AuthType == AuthKey {
		in.Secret = normalizeKeyText(in.Secret)
	}
	if in.Secret == "" && (row.Secret == "" || row.AuthType != in.AuthType) {
		return common.NewError("password or private key is required")
	}
	row.Name = in.Name
	row.Host = in.Host
	row.Port = in.Port
	row.Username = in.Username
	row.AuthType = in.AuthType
	if in.AuthType == AuthPassword {
		row.Passphrase = ""
	}
	switch {
	case in.ClearSudoPassword:
		row.SudoPassword = ""
	case in.SudoPassword != "":
		password, err := sealSecret(in.SudoPassword, secretFieldSudoPassword)
		if err != nil {
			return err
		}
		row.SudoPassword = password
	}
	if in.Secret == "" {
		return nil
	}
	if in.AuthType == AuthKey {
		if err := checkPrivateKey(in.Secret, in.Passphrase); err != nil {
			return err
		}
	}
	secret, err := sealSecret(in.Secret, secretFieldSecret)
	if err != nil {
		return err
	}
	passphrase, err := sealSecret(in.Passphrase, secretFieldPassphrase)
	if err != nil {
		return err
	}
	row.Secret = secret
	row.Passphrase = passphrase
	return nil
}

func (s *SshAccessService) ensureNameFree(name string, ignoreID int) error {
	var count int64
	if err := database.GetDB().Model(&model.SshAccess{}).Where("name = ? AND id <> ?", name, ignoreID).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return common.NewError("SSH access with this name already exists")
	}
	return nil
}

func (s *SshAccessService) Create(in *SshAccessInput) (*model.SshAccess, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	if err := s.ensureNameFree(in.Name, 0); err != nil {
		return nil, err
	}
	row := &model.SshAccess{}
	if err := s.apply(row, in); err != nil {
		return nil, err
	}
	if err := database.GetDB().Create(row).Error; err != nil {
		return nil, err
	}
	return row, nil
}

func (s *SshAccessService) Update(id int, in *SshAccessInput) (*model.SshAccess, error) {
	if err := in.normalize(); err != nil {
		return nil, err
	}
	row, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if err := s.ensureNameFree(in.Name, id); err != nil {
		return nil, err
	}
	if err := s.apply(row, in); err != nil {
		return nil, err
	}
	if err := database.GetDB().Save(row).Error; err != nil {
		return nil, err
	}
	return row, nil
}

func (s *SshAccessService) Delete(id int) error {
	res := database.GetDB().Delete(&model.SshAccess{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return common.NewError("SSH access not found")
	}
	return nil
}

func (s *SshAccessService) ForgetHosts(id int) error {
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	row.KnownHosts = nil
	return database.GetDB().Save(row).Error
}

func (s *SshAccessService) rememberHost(id int, address, fingerprint string) error {
	row, err := s.Get(id)
	if err != nil {
		return err
	}
	if row.KnownHosts == nil {
		row.KnownHosts = map[string]string{}
	}
	row.KnownHosts[address] = fingerprint
	return database.GetDB().Save(row).Error
}

func (s *SshAccessService) Target(id int, address string) (*SshTarget, error) {
	row, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if address == "" {
		address = row.Host
	}
	host, err := netsafe.NormalizeHost(address)
	if err != nil {
		return nil, common.NewError("server address is required")
	}
	secret, err := openSecret(row.Secret, secretFieldSecret)
	if err != nil {
		return nil, err
	}
	passphrase, err := openSecret(row.Passphrase, secretFieldPassphrase)
	if err != nil {
		return nil, err
	}
	sudoPassword, err := openSecret(row.SudoPassword, secretFieldSudoPassword)
	if err != nil {
		return nil, err
	}
	return &SshTarget{
		AccessID:     row.Id,
		Host:         host,
		Port:         row.Port,
		Username:     row.Username,
		AuthType:     row.AuthType,
		Secret:       secret,
		Passphrase:   passphrase,
		SudoPassword: sudoPassword,
		KnownHosts:   row.KnownHosts,
		Remember:     s.rememberHost,
	}, nil
}
