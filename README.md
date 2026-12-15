# Scuttle

Scuttle puts your Docker images in one mouse-friendly terminal table. Filter by
name or age, check the tags you want to remove, and click **Remove selected**.
You see the exact tags and Docker host before you confirm. Images used by
running or stopped containers are protected.

![Scuttle’s image table with two tags selected for removal](docs/ui-preview.png)

## Try it

With Go 1.22 or newer, try the demo on sample images. Every removal is simulated.

```sh
git clone https://github.com/QuentinTorg/scuttle.git
cd scuttle
go run . --demo
```

Ready for your own images? Run `go run .` in the same directory. Scuttle uses
your Docker CLI and its current context, including remote hosts.

[Install and share Scuttle](docs/guide.md#install-and-share) · [Remote hosts](docs/guide.md#remote-hosts) · [Controls and removal safeguards](docs/guide.md#using-the-table)
