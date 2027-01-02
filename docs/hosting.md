# Where to install it

What to click at the provider you rent a server from, or on the router of your home. And what OpenRegia looks at before it installs anything.

## The check before installing

_From version 1.17.0._ `./openregia.sh install` looks at the computer first, and changes nothing until it has finished. On Windows it is `.\openregia.ps1 install`. To look without installing:

```bash
bash openregia.sh check --domain radio.example.com
```

It looks at the processor, the memory, the free space, the clock, the network, Docker, the ports, and where your domain leads. Each line begins with one of these:

- `[ok]`: nothing to do;
- `[??]`: it works, or will work, but read what it says;
- `[no]`: OpenRegia would not work. The installation stops here, and says how to put it right.

If you know better, `install --no-check` goes straight on (`-NoCheck` on Windows).

To learn the address of the computer on the internet and the right time, it asks `1.1.1.1`, which belongs to Cloudflare. It does not send your domain or anything else there.

**It cannot tell whether the ports are open from outside**: only somebody outside can. Once OpenRegia is installed, the [Check-up](upkeep.md#check-up) comes in from your domain and tries.

## What you need everywhere

- **A server with 2 GB of memory**, and Ubuntu or Debian on it. 1 GB is enough for one or two stations, with [settings made for it](upkeep.md#a-server-with-1-gb-of-memory). Intel/AMD and ARM are both fine.
- **An IPv4 address.** GitHub, where OpenRegia comes from, cannot be reached with IPv6 alone.
- **These ports open**, all TCP:

| Port | For |
| --- | --- |
| 80 and 443 | the pages, the player and the certificate |
| 8000 | players that use the direct address, and programs for DJs |
| 8001 | DJs with a Shoutcast program, if you have any |
| 2022 | sending music with SFTP, if you use it |

- **A record of type A** in the DNS of your domain, with the IPv4 address of the server. Delete the one of type AAAA, if there is one that you did not make: with that one the certificate does not arrive.

Then connect to the server with SSH and [install](../README.md#install).

The names of the buttons below are those of January 2027: providers change them now and then.

## Hetzner

1. In [Hetzner Console](https://console.hetzner.com) open your project, then **Servers > Add server**.
2. In **Image** choose Ubuntu. In **Networking** keep the public IPv4 on.
3. In **SSH keys** add yours, and create the server.
4. Without a firewall every port is open, and there is nothing else to do. If you want one: **Firewalls > Create Firewall**, an inbound rule for each port of the table and one for port 22, which is SSH, then **Apply to > Servers**. What is not in the list is closed.

## OVHcloud

1. Order a VPS with Ubuntu or Debian. The address and the user for SSH arrive by email.
2. The ports are open. OVHcloud has a filter of its own, the Edge Network Firewall, which lets through everything that none of your rules forbids: in **Bare Metal Cloud > Network > IP addresses** the **Edge Firewall** column tells whether it is on.
3. During an attack it turns itself on, with the rules you have written. If you have some, check that they let the ports of the table through.

## DigitalOcean

1. Open **Create Droplet** and choose the region that is closest to who listens to you.
2. In **Choose an image**, tab **OS**, take Ubuntu. In **Authentication** take **SSH Keys**.
3. Press **Create Droplet**.
4. Without a firewall every port is open. If you create one (**Networking > Firewalls > Create Firewall**), add an inbound rule for each port of the table, keep the one for SSH, and write the name of the Droplet in **Apply to Droplets**. What is not in the list is closed.

## Oracle Cloud

Here every port is closed except the one of SSH, and this is what stops most people.

1. Create an instance with Ubuntu. Both the ARM kind and the AMD one work. Let it have a public IPv4 address.
2. Open **Virtual Cloud Networks**, then the network of the instance.
3. In the **Security** tab open the security list, then **Security rules**, and press **Add Ingress Rules**.
4. Write `0.0.0.0/0` as source, TCP as protocol, and the destination ports `80`, `443` and `8000`, with commas between them. Add 8001 and 2022 only if you need them.

The Ubuntu images of Oracle also have rules of their own inside the server. Docker writes its rules before those, so you do not have to touch them.

## Contabo

1. Order a VPS with Ubuntu or Debian. The address and the password arrive by email.
2. Without a firewall every port is open. If you create one (**Network Services > Firewall**), everything that comes in is closed until you allow it: add a rule for each port of the table and one for port 22, then give it your VPS.

## A computer at home

It works, with three conditions: the computer stays on, the line is good enough, and your provider lets people in.

**Does your line let people in?** Find the address that your router has on the internet, in its page, and compare it with the one that `openregia.sh check` writes.

- If they are the same, go on.
- If they are different, or if the one of the router begins with 100 and a second number from 64 to 127, your provider shares one address among many customers. Nobody can come in. Ask them for a public IPv4 address: some give it for free to who asks, some for a fee, some never. Otherwise rent a server.

**On the router:**

1. Always give the computer the same address inside your home. It is often called *DHCP reservation* or *static lease*.
2. Look for *port forwarding*, or *virtual server*. Send ports 80, 443 and 8000, TCP, to that address.
3. If your address on the internet changes, use a dynamic DNS service: many routers have one inside. In the DNS of your domain put a CNAME record that leads to the name it gives you.

**On the computer:**

- turn off sleep, and on a laptop also what happens when you close the lid;
- on Windows, set Docker Desktop to start when you sign in. After a restart of Windows somebody has to sign in, or the radio stays silent.

**How many people can listen?** Each one takes as much upload as the quality they hear: a hundred at 128 kbit/s are 13 Mbit/s, all the time. Keep half of your upload free, or the sound stops when somebody at home sends a video.

Some routers do not let you open your own domain from inside your home. Try from a phone on mobile data before you think it does not work.

## When there is already a web server

If ports 80 and 443 belong to another website, both can stay. Install OpenRegia on other ports:

```bash
bash openregia.sh install --http-port 127.0.0.1:8080 --https-port 127.0.0.1:8443
```

Then let the web server pass your domain on to port 8080. The certificate stays with the web server. With nginx:

```nginx
server {
  listen 443 ssl;
  server_name radio.example.com;
  # ssl_certificate and ssl_certificate_key: those of your domain
  client_max_body_size 0;
  location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_buffering off;
    proxy_read_timeout 1h;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
  }
}
```

In OpenRegia turn on **System > Settings > There's another proxy in front of this server**: without it every listener would seem to come from the same address. Leave **Domain** empty there, or OpenRegia asks for a certificate too, and write `https://radio.example.com` in **Public address**.

With Cloudflare in front, in its DNS page press the orange cloud, so that it becomes grey. A radio is a download that never ends, and programs for DJs cannot get through its proxy.

## Little memory

With 1 GB turn on [the settings for small servers](upkeep.md#a-server-with-1-gb-of-memory), and add some swap. Without it, the system closes a program when the memory runs out, and it can be the radio. This adds 1 GB on the disk:

```bash
sudo fallocate -l 1G /swapfile && sudo chmod 600 /swapfile
sudo mkswap /swapfile && sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab
```
