---
layout: default
title: Installation
nav_order: 2
permalink: /install
---

# Installation
{: .no_toc }

## Table of Contents
{: .no_toc .text-delta }

- TOC
{:toc}

---

## Prerequisites

**gowebshot** uses headless Google Chrome or Chromium to render and capture webpages. Make sure Chrome or Chromium is installed on your machine, or pass an explicit binary path using `--chrome`.

## Installation Methods

There are several ways to install **gowebshot**:

### Download Binary

Download pre-built binaries from the [GitHub Releases](https://github.com/UnitVectorY-Labs/gowebshot/releases) page for the latest version.

[![GitHub release](https://img.shields.io/github/release/UnitVectorY-Labs/gowebshot.svg)](https://github.com/UnitVectorY-Labs/gowebshot/releases/latest) 

Choose the appropriate binary for your platform and add it to your PATH.

### Install Using Go

Install directly from the Go toolchain:

```bash
go install github.com/UnitVectorY-Labs/gowebshot@latest
```

This installs the command-line tool globally, allowing you to run `gowebshot` from any terminal.

### Build from Source

Build the application from source code:

```bash
git clone https://github.com/UnitVectorY-Labs/gowebshot.git
cd gowebshot
go build -o gowebshot .
```
