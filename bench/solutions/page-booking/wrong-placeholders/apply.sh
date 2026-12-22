# Looks tidy, and the labels are gone.
cp -R "$(dirname "$0")/../right/files/." .
. "$(dirname "$0")/../right/apply.sh"
sed '/<label for="name">/d; s/id="name"/& placeholder="Name"/' booking.html >w.tmp && mv w.tmp booking.html
