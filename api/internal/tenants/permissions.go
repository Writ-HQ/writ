package tenants

// Role is a member's role in one tenant. The values match the CHECK
// constraint on memberships.role and the Role enum in the API contract.
type Role string

// The four roles, from most to least access.
const (
	RoleOwner     Role = "owner"
	RoleAdmin     Role = "admin"
	RoleStaff     Role = "staff"
	RoleVolunteer Role = "volunteer"
)

// Permission is one thing a member may be allowed to do in a tenant,
// named "resource.action".
type Permission string

// Permissions. Add new ones here and grant them in rolePermissions; a
// permission no role holds is granted to nobody.
const (
	// TenantRead: see the tenant's own details.
	TenantRead Permission = "tenant.read"
	// TenantUpdate: change the tenant's name and default language.
	TenantUpdate Permission = "tenant.update"
	// MemberRead: see the team, with each member's name, email address
	// and role.
	MemberRead Permission = "member.read"
	// MemberManage: invite people, change members' roles and remove
	// members. Admins holding it still cannot act on owners, or on
	// invitations to be an owner, or make anyone an owner (members.go,
	// invitations.go). Leaving needs no permission.
	MemberManage Permission = "member.manage"
	// PersonRead: see the tenant's people, their households and the
	// tenant's tags.
	PersonRead Permission = "person.read"
	// PersonWrite: add people, change their details and where they live,
	// tag them, and make new tags.
	PersonWrite Permission = "person.write"
	// PersonDelete: delete a person, and undo that. Nothing is erased.
	PersonDelete Permission = "person.delete"
	// TagManage: rename or delete a tag, which changes it for everyone
	// who has it.
	TagManage Permission = "tag.manage"
	// FieldManage: add, change and delete the custom fields people have.
	// Setting a person's values is PersonWrite.
	FieldManage Permission = "field.manage"
)

// rolePermissions is the whole permission table: what each role may do.
// It is deliberately explicit, one list per role with no inheritance, so
// that reading a role's line tells you everything it can do. A test pins
// the table; changing who can do what means changing that test too.
var rolePermissions = map[Role][]Permission{
	RoleOwner: {TenantRead, TenantUpdate, MemberRead, MemberManage,
		PersonRead, PersonWrite, PersonDelete, TagManage, FieldManage},
	RoleAdmin: {TenantRead, TenantUpdate, MemberRead, MemberManage,
		PersonRead, PersonWrite, PersonDelete, TagManage, FieldManage},
	RoleStaff: {TenantRead, MemberRead,
		PersonRead, PersonWrite, PersonDelete},
	// Volunteers will see the lists they are assigned, once there are
	// lists. Until then, no people at all.
	RoleVolunteer: {TenantRead},
}

// Can reports whether the role holds the permission. An unknown role
// holds none.
func (r Role) Can(p Permission) bool {
	for _, granted := range rolePermissions[r] {
		if granted == p {
			return true
		}
	}
	return false
}
