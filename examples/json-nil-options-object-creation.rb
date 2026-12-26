# JSON text that names a Ruby class could make the json gem create an object of
# it, when a program passed nil as the options (CVE-2020-10663).
# whichver: package = gem:json
# whichver: advisory = GHSA-jphg-qwrw-7w9g

require 'json'

class Marker
  def self.json_creatable?
    true
  end

  def self.json_create(_)
    new
  end
end

# The first and the newest releases take options only as keywords, or not at all.
unless JSON.method(:parse).parameters.any? { |kind, _| [:opt, :rest].include?(kind) }
  puts 'whichver: absent JSON.parse takes no second argument'
  exit
end

result = JSON.parse('{"json_class":"Marker"}', nil)
if result.is_a?(Marker)
  puts 'whichver: affected the text created a Marker'
elsif result == { 'json_class' => 'Marker' }
  puts 'whichver: unaffected'
end
