# Deploying Airavata with Ansible

These scripts hold the whole SciGaP production: the servers, every service that
runs on them, their settings and the portals. Settings are in the inventory,
secrets are in encrypted `vault.yml` files next to them.

Only `inventories/scigap/production` is kept up to date.

## Setup

You need Python 3.13 or newer, [Docker](https://docs.docker.com/get-docker/)
with buildx, git and rsync on your own machine. Docker only builds the programs
there; nothing on the servers runs in it.

    python3 -m venv ENV
    source ENV/bin/activate # each time before using Ansible
    pip install -r requirements.txt

The servers run Ubuntu 24.04.

## Servers and services

Every service is a system service of its own. It starts at boot, comes back
after a crash and can be stopped without touching the others.

| Server | Services | Playbook |
| --- | --- | --- |
| prod-scigap-db | MariaDB | `database.yml` |
| prod-scigap-keycloak | MariaDB, Keycloak, nginx | `keycloak.yml` |
| prod-scigap-airavata | ZooKeeper, Kafka, Kafka REST proxy, RabbitMQ, HAProxy, Airavata | `airavata.yml` |
| prod-scigap-portal | Apache, tusd, one service per Django portal | `django.yml` |
| prod-scigap-portal | PHP-FPM with scigap.org | `pga-scigap-prod.yml` |
| prod-smiles-portal | Apache, PostgreSQL, Redis, data catalog, SMILES portal and its upload worker | `django.yml` |

Airavata's own programs are `airavata-api-server`, which holds the
orchestrator, registry, credential store, profile and sharing services, and
`airavata-helix@NAME` with the names `controller`, `participant`, `pre-wm`,
`post-wm`, `parser-wm`, `email-monitor` and `realtime-monitor`.
`systemctl restart airavata` restarts them all, and a timer does so weekly.

## Deploy

`site.yml` deploys everything in the right order. Add `--ask-vault-pass` to
each command.

    ansible-playbook -i inventories/scigap/production site.yml
    ansible-playbook -i inventories/scigap/production airavata.yml --tags kafka
    ansible-playbook -i inventories/scigap/production django.yml --limit seagrid

The tags have the names of the services. A changed setting restarts its service.

- `group_vars/all/versions.yml` lists the versions. Change them there to update
  something.
- A repository in that file can be a path on your machine, for commits that are
  not on GitHub. scigap.org is the exception: its server gets the code and theme
  itself, from the repositories in `pga_config/scigap/vars.yml`.
- Airavata is built from the last commit of the checkout you run this from.

## Take something down

    ansible-playbook -i inventories/scigap/production teardown.yml -e part=kafka

This removes one part from one server after you type the server's name.
Databases, files of users, logs, disks, certificates and addresses stay, and
deploying the part again uses them. To only stop a service, use `systemctl stop`
on its server.

## New servers

`infrastructure.yml` creates missing servers, disks, addresses and firewall
rules on Jetstream2. It needs the clouds `cis250568` and `che070035` in your
`clouds.yaml`. Then:

1.  Create a file system on the data disk with `mkfs.ext4` and put its UUID in
    `data_volume_uuid` of the server's variables.
2.  Restore the databases and user files, if there are any.
3.  Run `site.yml`. The host names must point to the server by then, because
    Let's Encrypt checks them.
4.  Without a restored Keycloak database, create the first administrator on the
    server with `kc.sh bootstrap-admin user`.

## Without security updates

- Libraries in Airavata: Keycloak client 2.5, RESTEasy 3.0, ZooKeeper client
  3.4, Helix 0.9, Curator 2.8, Netty 3.2, Jackson 1.9, Derby 10.13, Groovy 2.4,
  iBATIS, Dozer, JSch
- Libraries in web pages: Vue 2 and Bootstrap 4 in the Django portals, Bootstrap
  3 on scigap.org

Airavata's output parsing needs Docker on its server, which these scripts do not
install.

## Other playbooks

`zabbix.yml`, `dev_*.yml` and `local_*.yml` are older and not maintained.
