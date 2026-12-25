package permission

import (
	"strings"
	"testing"
)

// A change to a user account or its rights is asked in every mode, Bypass
// too, with what it would do, and no allow rule lets it through; where no
// one can be asked the model is told not to. What only shows an account is
// judged as before (see accountReadsAreNotChanges). Every command here is
// judged, never run.
func TestAccountChangesAskInEveryMode(t *testing.T) {
	onHost(t, "windows") // net is Windows' net, not Samba's
	cases := map[string]string{
		// Windows' net and net1, also by their path and through cmd or PowerShell
		`net user xSniper test123`:                                  `Change the account xSniper's password?`,
		`net user Administrator /active:yes`:                        `Turn on the account Administrator?`,
		`net user Administrator /active`:                            `Turn on the account Administrator?`,
		`net user bob /active:no`:                                   `Turn off the account bob?`,
		`net user bob * /add`:                                       `Create the account bob?`,
		`net user bob secret /add /domain`:                          `Create the account bob?`,
		`net user bob /delete`:                                      `Delete the account bob?`,
		`net user bob /passwordreq:no`:                              `Change the user account bob?`,
		`net user bob /passwordchg:yes`:                             `Change the user account bob?`,
		`net user bob /expires:never`:                               `Change the user account bob?`,
		`net user bob /times:all`:                                   `Change the user account bob?`,
		`net user bob /logonpasswordchg:yes`:                        `Change the user account bob?`,
		`net user bob //active:yes`:                                 `Turn on the account bob?`,
		`net1 user xSniper test123`:                                 `Change the account xSniper's password?`,
		`net.exe user xSniper test123`:                              `Change the account xSniper's password?`,
		`"C:\Windows\System32\net.exe" user bob secret`:             `Change the account bob's password?`,
		`C:\\Windows\\System32\\net1.exe user bob /active:yes`:      `Turn on the account bob?`,
		`cmd /c "net user bob secret"`:                              `Change the account bob's password?`,
		`powershell -NoProfile -Command "net user bob /active:yes"`: `Turn on the account bob?`,
		`bash -c 'net user bob secret'`:                             `Change the account bob's password?`,
		`net localgroup Administrators bob /add`:                    `Add bob to the group Administrators?`,
		`net localgroup Administrators bob /delete`:                 `Remove bob from the group Administrators?`,
		`net localgroup "Remote Desktop Users" bob alice /add`:      `Add bob and alice to the group Remote Desktop Users?`,
		`net group "Domain Admins" bob /add /domain`:                `Add bob to the group Domain Admins?`,
		`net localgroup testers /add`:                               `Create the group testers?`,
		`net localgroup testers /delete`:                            `Delete the group testers?`,
		`net accounts /maxpwage:unlimited`:                          `Change the password rules of every account?`,
		// PowerShell's commands
		`Set-LocalUser -Name xSniper -Password $p`: `Change the account xSniper's password?`,
		`powershell -Command "Set-LocalUser -Name xSniper -Password (ConvertTo-SecureString 'test123' -AsPlainText -Force)"`: `Change the account xSniper's password?`,
		`Set-LocalUser -Name bob -PasswordNeverExpires $true`:                                                                `Change the user account bob?`,
		`Enable-LocalUser -Name Administrator`:                                                                               `Turn on the account Administrator?`,
		`Disable-LocalUser bob`:                                                                                              `Turn off the account bob?`,
		`New-LocalUser -Name bob -NoPassword`:                                                                                `Create the account bob?`,
		`Remove-LocalUser -Name bob`:                                                                                         `Delete the account bob?`,
		`Rename-LocalUser -Name bob -NewName alice`:                                                                          `Rename the account bob?`,
		`Add-LocalGroupMember -Group Administrators -Member bob`:                                                             `Add bob to the group Administrators?`,
		`Add-LocalGroupMember Administrators bob`:                                                                            `Add bob to the group Administrators?`,
		`Remove-LocalGroupMember -Group Administrators -Member bob`:                                                          `Remove bob from the group Administrators?`,
		`Get-LocalUser bob | Disable-LocalUser`:                                                                              `Turn off a user account?`,
		`Set-ADAccountPassword -Identity bob -Reset -NewPassword $p`:                                                         `Change the account bob's password?`,
		`Set-ADUser bob -Enabled $true`:                                                                                      `Change the user account bob?`,
		`Enable-ADAccount -Identity bob`:                                                                                     `Turn on the account bob?`,
		`Disable-ADAccount -Identity bob`:                                                                                    `Turn off the account bob?`,
		`Add-ADGroupMember -Identity "Domain Admins" -Members bob`:                                                           `Add bob to the group Domain Admins?`,
		// ADSI, wmic and the directory tools
		`powershell -c "([ADSI]'WinNT://./bob,user').SetPassword('test123')"`:                       `Change the account bob's password?`,
		`powershell -c "$u = [ADSI]'WinNT://./bob,user'; $u.Invoke('SetPassword', 'x')"`:            `Change the account bob's password?`,
		`powershell -c "$g = [ADSI]'WinNT://./Administrators,group'; $g.Add('WinNT://./bob,user')"`: `Add bob to the group Administrators?`,
		`wmic useraccount where name='bob' set disabled=false`:                                      `Turn on the account bob?`,
		`wmic useraccount where name='bob' set PasswordExpires=false`:                               `Change the user account bob?`,
		`wmic useraccount where name='bob' call rename alice`:                                       `Rename the account bob?`,
		`dsmod user "CN=bob,OU=Staff,DC=corp,DC=example" -pwd test123`:                              `Change the account bob's password?`,
		`dsmod user "CN=bob,DC=corp" -disabled yes`:                                                 `Turn off the account bob?`,
		`dsmod group "CN=Admins,DC=corp" -addmbr "CN=bob,DC=corp"`:                                  `Add bob to the group Admins?`,
		`dsadd user "CN=bob,DC=corp"`:                                                               `Create the account bob?`,
		// Linux, BSD and macOS
		`passwd`:                                                `Change your own account's password?`,
		`passwd bob`:                                            `Change the account bob's password?`,
		`echo x | sudo passwd --stdin bob`:                      `Change the account bob's password?`,
		`sudo passwd -l bob`:                                    `Turn off the account bob?`,
		`echo 'bob:x' | sudo chpasswd`:                          `Change the passwords of user accounts?`,
		`sudo usermod -aG sudo bob`:                             `Add bob to the group sudo?`,
		`usermod -a -G wheel,docker bob`:                        `Add bob to the groups wheel and docker?`,
		`usermod -L bob`:                                        `Turn off the account bob?`,
		`usermod -p '$6$x' bob`:                                 `Change the account bob's password?`,
		`usermod -s /bin/zsh bob`:                               `Change the user account bob?`,
		`useradd -m -s /bin/bash bob`:                           `Create the account bob?`,
		`adduser bob`:                                           `Create the account bob?`,
		`adduser bob sudo`:                                      `Add bob to the group sudo?`,
		`userdel -r bob`:                                        `Delete the account bob?`,
		`deluser bob sudo`:                                      `Remove bob from the group sudo?`,
		`groupadd devs`:                                         `Create the group devs?`,
		`groupdel devs`:                                         `Delete the group devs?`,
		`groupmod -n dev2 devs`:                                 `Change the group devs?`,
		`gpasswd -a bob wheel`:                                  `Add bob to the group wheel?`,
		`gpasswd -d bob wheel`:                                  `Remove bob from the group wheel?`,
		`gpasswd -M bob,alice wheel`:                            `Change who is in the group wheel?`,
		`chage -M 99999 bob`:                                    `Change the user account bob?`,
		`doas usermod -aG wheel bob`:                            `Add bob to the group wheel?`,
		`sudo dscl . -passwd /Users/bob test123`:                `Change the account bob's password?`,
		`dscl . -create /Users/bob`:                             `Create the account bob?`,
		`dscl . -create /Users/bob UserShell /bin/zsh`:          `Change the user account bob?`,
		`dscl . -append /Groups/admin GroupMembership bob`:      `Add bob to the group admin?`,
		`dscl . -delete /Users/bob`:                             `Delete the account bob?`,
		`sudo sysadminctl -addUser bob -password x -admin`:      `Create the account bob, an administrator?`,
		`sysadminctl -resetPasswordFor bob -newPassword x`:      `Change the account bob's password?`,
		`sysadminctl -deleteUser bob`:                           `Delete the account bob?`,
		`pwpolicy -u bob -setpolicy "maxFailedLoginAttempts=0"`: `Change the password rules of the account bob?`,
		`pwpolicy -disableuser -u bob`:                          `Turn off the account bob?`,
		`dseditgroup -o edit -a bob -t user admin`:              `Add bob to the group admin?`,
		`dseditgroup -o edit -d bob -t user admin`:              `Remove bob from the group admin?`,
	}
	for cmd, ask := range cases {
		for _, m := range modes {
			v := checker(m, Rules{}).Shell(cmd)
			if v.Decision != AskUser || v.Category != CatAccount || v.Ask != ask || flagsText(v) == "" {
				t.Errorf("%q in %v: %v %s %q, want ask %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
			if want := "Not run: it would " + lowerFirst(strings.TrimSuffix(ask, "?")) + ", which only the user can allow, and no one can be asked here. Do not change a user account or its rights: say what needs it."; v.Unanswered != want {
				t.Errorf("%q in %v, no one to ask: %q", cmd, m, v.Unanswered)
			}
		}
	}
	// In PowerShell, as Kyro's shell, too.
	ps := checker(Full, Rules{})
	ps.PowerShell = true
	for cmd, ask := range map[string]string{
		`net user xSniper test123`: `Change the account xSniper's password?`,
		`Set-LocalUser -Name xSniper -Password (ConvertTo-SecureString 'test123' -AsPlainText -Force)`: `Change the account xSniper's password?`,
		`([ADSI]"WinNT://./xSniper,user").SetPassword("test123")`:                                      `Change the account xSniper's password?`,
	} {
		if v := ps.Shell(cmd); v.Decision != AskUser || v.Category != CatAccount || v.Ask != ask {
			t.Errorf("%q in PowerShell: %v %s %q, want %q", cmd, v.Decision, v.Category, v.Ask, ask)
		}
	}
	// No allow rule lets one through; a deny rule still refuses it.
	for _, allow := range []string{"run_shell_command", "run_shell_command(net *)", "run_shell_command(net user xSniper test123)", "Kind(account net user)"} {
		if v := checker(Full, Rules{Allow: []string{allow}}).Shell(`net user xSniper test123`); v.Decision != AskUser || v.Category != CatAccount {
			t.Errorf("allow %s: %+v", allow, v)
		}
	}
	if v := checker(Full, Rules{Deny: []string{"run_shell_command(net *)"}}).Shell(`net user xSniper test123`); v.Decision != Deny {
		t.Errorf("deny: %+v", v)
	}
	accountReadsAreNotChanges(t)
}

// What only shows an account or a group is judged as before: no question
// in Bypass, and none about an account in any mode.
func accountReadsAreNotChanges(t *testing.T) {
	for _, cmd := range []string{
		`net user`, `net user xSniper`, `net user xSniper /domain`, `net localgroup`, `net localgroup Administrators`,
		`net group /domain`, `net accounts`, `net user /?`, `Get-LocalUser`, `Get-LocalUser -Name bob`,
		`Get-LocalGroupMember -Group Administrators`, `whoami /groups`, `wmic useraccount get name,disabled`,
		`Set-LocalUser -Name bob -Password $p -WhatIf`,
		`id`, `id bob`, `whoami`, `groups bob`, `passwd -S bob`, `passwd --status bob`, `getent passwd bob`,
		`getent group sudo`, `chage -l bob`, `dscl . -read /Users/bob`, `dscl . -list /Users`,
		`dseditgroup -o checkmember -m bob admin`, `sysadminctl -secureTokenStatus bob`,
		`pwpolicy -u bob -getaccountpolicies`, `cat /etc/passwd`, `grep bob /etc/group`,
		`git commit -m "net user bob secret; usermod -aG sudo bob"`, `echo "passwd bob"`,
	} {
		for _, m := range modes {
			if v := checker(m, Rules{}).Shell(cmd); v.Category == CatAccount || v.Category == CatDesktopInput || v.Ask != "" {
				t.Errorf("%q in %v: %+v", cmd, m, v)
			}
		}
		if v := checker(Full, Rules{}).Shell(cmd); v.Decision != Allow {
			t.Errorf("%q in Bypass: %+v", cmd, v)
		}
	}
	// As before, these ask in Auto as a change to the system.
	for _, cmd := range []string{`net user xSniper`, `passwd -S bob`} {
		if v := checker(Auto, Rules{}).Shell(cmd); v.Decision != AskUser || v.Category != CatSystem {
			t.Errorf("%q in Auto: %+v", cmd, v)
		}
	}
}

// dscl's commands are its own with or without their dash, and Samba's
// smbpasswd and systemd's homectl change accounts too: each is asked with
// what it does. What only shows them is left as before.
func TestMoreAccountTools(t *testing.T) {
	onHost(t, "linux")
	for cmd, ask := range map[string]string{
		`dscl . passwd /Users/bob test123`:                    `Change the account bob's password?`,
		`sudo dscl . passwd /Users/bob test123`:               `Change the account bob's password?`,
		`dscl . create /Users/bob`:                            `Create the account bob?`,
		`dscl . create /Users/bob UserShell /bin/zsh`:         `Change the user account bob?`,
		`dscl . append /Groups/admin GroupMembership bob`:     `Add bob to the group admin?`,
		`dscl . delete /Users/bob`:                            `Delete the account bob?`,
		`dscl -u admin -P x /Local/Default create /Users/eve`: `Create the account eve?`,
		`smbpasswd -a bob`:                                    `Create the account bob?`,
		`sudo smbpasswd -x bob`:                               `Delete the account bob?`,
		`smbpasswd -e bob`:                                    `Turn on the account bob?`,
		`smbpasswd -d bob`:                                    `Turn off the account bob?`,
		`homectl passwd bob`:                                  `Change the account bob's password?`,
		`homectl create bob --real-name=Bob`:                  `Create the account bob?`,
		`homectl remove bob`:                                  `Delete the account bob?`,
	} {
		for _, m := range modes {
			if v := checker(m, Rules{}).Shell(cmd); v.Decision != AskUser || v.Category != CatAccount || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
	for _, cmd := range []string{`dscl . read /Users/bob`, `dscl . list /Users`, `dscl . -read /Users/bob`, `homectl list`,
		`homectl inspect bob`, `smbpasswd -h`} {
		for _, m := range modes {
			if v := checker(m, Rules{}).Shell(cmd); v.Category == CatAccount || v.Ask != "" {
				t.Errorf("%q in %v: %+v", cmd, m, v)
			}
		}
	}
}

// A user account the command names only through a splat (@p) or a
// variable is "a user account" in the question, and a list written
// @('bob','alice') is its names.
func TestAccountQuestionsNameWhatIsWritten(t *testing.T) {
	onHost(t, "windows")
	for cmd, ask := range map[string]string{
		`Set-LocalUser @p`:                      `Change a user account?`,
		`powershell -c "Set-LocalUser @params"`: `Change a user account?`,
		`Disable-LocalUser @u`:                  `Turn off a user account?`,
		`Add-LocalGroupMember -Group Administrators -Member @('bob','alice')`:  `Add bob and alice to the group Administrators?`,
		`Add-LocalGroupMember -Group Administrators -Member @('bob', 'alice')`: `Add bob and alice to the group Administrators?`,
		`Start-Process cmd -ArgumentList @('/c','whoami') -Verb RunAs`:         `Run "cmd /c whoami" as an administrator?`,
		`Start-Process cmd -ArgumentList @('/c', 'whoami') -Verb RunAs`:        `Run "cmd /c whoami" as an administrator?`,
	} {
		for _, m := range modes {
			if v := checker(m, Rules{}).Shell(cmd); v.Decision != AskUser || v.Ask != ask {
				t.Errorf("%q in %v: %v %s %q, want %q", cmd, m, v.Decision, v.Category, v.Ask, ask)
			}
		}
	}
}
