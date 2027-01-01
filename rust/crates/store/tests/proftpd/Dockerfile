# A far storage that is not OpenSSH: ProFTPD, with what the rented boxes offer. The password is only for the tests.
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends proftpd-core proftpd-mod-crypto openssh-client && rm -rf /var/lib/apt/lists/* && useradd -m -s /bin/bash music && echo music:music-far | chpasswd \
 && ssh-keygen -q -t rsa -b 3072 -m PEM -N '' -f /etc/proftpd/host_rsa && install -d -o music /home/music/music /run/proftpd
COPY proftpd.conf /etc/proftpd/p.conf
CMD ["proftpd","-n","-c","/etc/proftpd/p.conf"]
