// Package vmcall places a call through a running VM image with the phone
// farm (docs/vm-image.md, #822). Its test runs only when
// appliance/test/boot.sh names the VM: it makes two extensions with a desk
// phone each through the console's API, registers two farm phones on the
// VM's Asterisk over the runner's tap network, and checks a call between
// them: ringing, audio both ways, DTMF and the hang-up.
package vmcall
