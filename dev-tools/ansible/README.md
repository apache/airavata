# Deploying Airavata with Ansible

These scripts hold the whole SciGaP production: the servers, every service that
runs on them, their settings and the portals. Settings are in the inventory,
secrets are in encrypted `vault.yml` files next to them.

The inventory is `inventories/scigap/production`.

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
| prod-scigap-messaging | ZooKeeper, Kafka, RabbitMQ | `messaging.yml` |
| prod-scigap-airavata | Kafka REST proxy, HAProxy, Airavata | `airavata.yml` |
| prod-scigap-portal | Apache, tusd, one service per Django portal | `django.yml` |
| prod-scigap-portal | PHP-FPM with scigap.org | `pga-scigap-prod.yml` |
| prod-smiles-portal | Apache, PostgreSQL, Redis, data catalog, SMILES portal and its upload worker | `django.yml` |
| dreg, the dREG team's own | dREG portal, started by cron | `dreg.yml`, not in `site.yml` |

Airavata's own programs are `airavata-api-server`, which holds the
orchestrator, registry, credential store, profile and sharing services, and
`airavata-helix@NAME` with the names `controller`, `participant`, `pre-wm`,
`post-wm`, `parser-wm`, `email-monitor` and `realtime-monitor`.
`systemctl restart airavata` restarts them all, and a timer does so weekly.

## Deploy

`site.yml` deploys everything in the right order. Add `--ask-vault-pass` to
each command.

    ansible-playbook -i inventories/scigap/production site.yml
    ansible-playbook -i inventories/scigap/production messaging.yml --tags kafka
    ansible-playbook -i inventories/scigap/production django.yml --limit seagrid

The tags have the names of the services. A changed setting restarts its service.

- To update the programs, push to their branch and deploy again. Everything comes
  from the branch `release_branch` of each repository, and only what changed is
  built and restarted.
- `group_vars/all/versions.yml` lists the versions and repositories. Change them
  there to update something else.
- A repository can be a path on your machine.
- The BSR and tRecX apps of the AMOS gateway are private repositories in the
  `gt-artisan` organization. Run `gh auth setup-git` once so that git can read them.
- `--check --diff` shows what a deployment would change, except inside programs
  that it would build again.

## Take something down

    ansible-playbook -i inventories/scigap/production teardown.yml -e part=kafka

This removes one part from one server after you type the server's name, or
everything on it with `part=all`.
Databases, files of users, logs, disks, certificates and addresses stay, and
deploying the part again uses them. To only stop a service, use `systemctl stop`
on its server.

## New servers

`site.yml` starts with `infrastructure.yml`, which creates missing servers,
disks, addresses and firewall rules on Jetstream2. It needs the clouds
`cis250568` and `che070035` in your `clouds.yaml`. The host names must point to
the addresses in `hosts`, because Let's Encrypt checks them.

A server that is created again gets its old data disk with everything on it. An
empty disk gets a file system, empty databases and a first Keycloak
administrator. To fill new databases from backups, put a `DATABASE.sql.gz` for
each into one directory and pass it:

    ansible-playbook -i inventories/scigap/production site.yml -e mariadb_backups=/path/to/backups

If you interrupt this, drop the unfinished database before you try again.

## Without security updates

- Libraries in web pages: Vue 2 and Bootstrap 4 in the Django portals, Bootstrap
  3 on scigap.org

Airavata's output parsing starts Docker containers, so it does not work on these
servers. No gateway uses it.
