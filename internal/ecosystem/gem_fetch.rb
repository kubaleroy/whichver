# Resolves and downloads gems. Runs with network access in whichver's own Ruby
# image, so it only parses the registry's index and stores files: gems are
# unpacked and built later, without network.
#
# RubyGems and Bundler cannot resolve as of a date. The registry's compact index
# has the publishing date of every version, so this hands RubyGems' own resolver
# only the versions that existed back then.
require "digest"
require "fileutils"
require "json"
require "net/http"
require "rubygems/resolver"
require "time"

REQUEST = JSON.parse(File.read("/work/build/request.json"))
CACHE = "/cache"
NAME = /\A[A-Za-z0-9_][A-Za-z0-9._-]*\z/
FILE = /\A[A-Za-z0-9_][A-Za-z0-9._-]*\z/

at_exit do # Ruby itself puts the message before a long backtrace
  e = $!
  warn "error: #{e.class}: #{e.message.lines.first}" if e && !e.is_a?(SystemExit)
end

def get(url)
  uri = URI(url)
  proxy = uri.find_proxy
  tries = 0
  begin
    http = Net::HTTP.new(uri.host, uri.port, *(proxy ? [proxy.host, proxy.port, proxy.user, proxy.password] : [nil]))
    http.use_ssl = true
    http.open_timeout = http.read_timeout = 60
    res = http.get(uri.request_uri, "User-Agent" => "whichver", "Accept-Encoding" => "identity")
    raise IOError, "#{uri.host} answered #{res.code}" if res.code.to_i >= 500 || res.code == "429"
  rescue IOError, SystemCallError, Timeout::Error, OpenSSL::SSL::SSLError, SocketError
    raise if (tries += 1) == 3
    sleep tries
    retry
  end
  return nil if res.code == "404" || res.code == "403" && uri.path.start_with?("/info/")
  raise IOError, "#{uri.host} answered #{res.code} for #{uri.path}" unless res.code == "200"
  res.body
end

def store(path, data)
  FileUtils.mkdir_p(File.dirname(path))
  tmp = "#{path}.#{Process.pid}.#{rand(1 << 60)}"
  File.binwrite(tmp, data)
  File.rename(tmp, path)
end

def cached(path, max_age)
  File.binread(path) if max_age.nil? || Time.now - File.mtime(path) < max_age
rescue SystemCallError
  nil
end

def requirement(text)
  Gem::Requirement.new(*text.split("&"))
end

Entry = Struct.new(:version, :file, :sha, :ruby, :published, :deps)

LINUX = [Gem::Platform.new("#{REQUEST["cpu"]}-linux"), Gem::Platform.new("#{REQUEST["cpu"]}-linux-gnu")]

# Lists what can be installed on this machine: gems with compiled parts for it
# first, then the ones to build from source.
def entries(name)
  (@entries ||= {})[name] ||= begin
    raise "bad gem name in the registry" unless name.match?(NAME)
    path = "#{CACHE}/info/#{name}"
    text = cached(path, 3600)
    unless text
      text = get("https://index.rubygems.org/info/#{name}") || ""
      store(path, text)
    end
    list = text.lines.filter_map do |line|
      head, rest = line.chomp.split(" ", 2)
      next if rest.nil? || head == "---"
      number, platform = head.split("-", 2)
      next unless Gem::Version.correct?(number) && "#{name}-#{head}".match?(FILE)
      next unless platform.nil? || LINUX.include?(Gem::Platform.new(platform))
      deps, extra = rest.split("|", 2)
      extra = extra.to_s.split(",").to_h { |x| x.split(":", 2) }
      begin
        published = extra["created_at"] ? Time.parse(extra["created_at"]) : Time.at(0)
        Entry.new(Gem::Version.new(number), "#{name}-#{head}.gem", extra["checksum"], requirement(extra["ruby"] || ">= 0"), published,
          deps.split(",").map { |d| n, r = d.split(":", 2); Gem::Dependency.new(n, requirement(r)) })
      rescue ArgumentError
        next
      end
    end
    list.partition { |e| e.file != "#{name}-#{e.version}.gem" }.flatten
  end
end

class Candidate < Gem::Resolver::Specification
  attr_reader :entry
  def initialize(set, name, entry)
    super()
    @set, @name, @entry = set, name, entry
    @version, @dependencies = entry.version, entry.deps
  end

  def installable_platform?
    true # entries has seen to it
  end
end

class DatedSet < Gem::Resolver::Set
  def initialize(before, ruby)
    super()
    @before, @ruby = before, ruby
  end

  def prefetch(_) end

  def find_all(req)
    dep = req.dependency
    tested = dep.name == REQUEST["name"]
    found = entries(dep.name).select do |e|
      if tested
        e.version.to_s == REQUEST["version"]
      else
        (@before.nil? || e.published <= @before) && (!e.version.prerelease? || dep.requirement.prerelease?)
      end && dep.requirement.satisfied_by?(e.version) &&
        # A gem with compiled parts works only for the versions it was made for.
        ((!@ruby || tested) && e.file == "#{dep.name}-#{e.version}.gem" || e.ruby.satisfied_by?(RUBY))
    end
    found.uniq(&:version).map { |e| Candidate.new(self, dep.name, e) }
  end
end

RUBY = Gem::Version.new(REQUEST["ruby"])
before = REQUEST["before"].empty? ? nil : Time.parse(REQUEST["before"])
wanted = [Gem::Dependency.new(REQUEST["name"], "= #{REQUEST["version"]}")] +
  REQUEST["with"].map { |n, r| Gem::Dependency.new(n, *r) }

# The first years' dates and Ruby requirements are partly wrong, so an
# impossible set of dependencies is tried again with less strictness.
result = nil
failure = nil
[[before, true], [before, false], [nil, true], [nil, false]].uniq.each do |date, ruby|
  begin
    result = Gem::Resolver.new(wanted, DatedSet.new(date, ruby)).resolve
    warn "note: dependencies are not limited to the release date" if before && !date
    break
  rescue Gem::DependencyError => e
    failure ||= e
  end
end
abort "error: #{failure.message.lines.first.strip}" unless result

# Dependencies first, so that building a gem finds the ones it needs.
specs = result.to_h { |a| [a.name, a.spec] }
order = []
visit = lambda do |name, path|
  next if path.include?(name) || order.include?(name) || !specs[name]
  specs[name].dependencies.each { |d| visit.(d.name, path + [name]) }
  order << name
end
specs.each_key { |n| visit.(n, []) }

FileUtils.mkdir_p("/work/files")
order.each do |name|
  e = specs[name].entry
  path = "#{CACHE}/gems/#{e.file}"
  data = cached(path, nil)
  unless data && Digest::SHA256.hexdigest(data) == e.sha
    data = get("https://rubygems.org/gems/#{e.file}") or abort "error: #{e.file} is gone from the registry"
    abort "error: #{e.file} has the wrong checksum" if e.sha && Digest::SHA256.hexdigest(data) != e.sha
    store(path, data)
  end
  File.binwrite("/work/files/#{e.file}", data)
end
File.write("/work/files/order", order.map { |n| "#{n} #{specs[n].version} #{specs[n].entry.file}\n" }.join)
